package telemetry_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/log"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/9Ashwin/vera/internal/telemetry"
)

type recordingLogProcessor struct {
	mu      sync.Mutex
	records []sdklog.Record
}

func (p *recordingLogProcessor) OnEmit(_ context.Context, rec *sdklog.Record) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.records = append(p.records, rec.Clone())
	return nil
}

func (p *recordingLogProcessor) Enabled(context.Context, sdklog.EnabledParameters) bool {
	return true
}

func (p *recordingLogProcessor) Shutdown(context.Context) error   { return nil }
func (p *recordingLogProcessor) ForceFlush(context.Context) error { return nil }

func (p *recordingLogProcessor) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.records)
}

func TestInitLocalOnlyProducesValidTraceID(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")

	ctx := t.Context()
	prov, err := telemetry.Init(ctx, telemetry.Options{
		ServiceName: "vera-unit-test",
	})
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	t.Cleanup(func() {
		if err := prov.Shutdown(context.Background()); err != nil {
			t.Errorf("Shutdown failed: %v", err)
		}
	})

	if got := prov.ExportTarget(); got != "local_only" {
		t.Fatalf("ExportTarget() = %q, want %q", got, "local_only")
	}
	if prov.TracerProvider() == nil {
		t.Fatal("TracerProvider() is nil; noop processor fallback failed")
	}

	spanCtx, span := telemetry.StartObservation(ctx, telemetry.TraceMeta{
		Name:    "local-trace-check",
		ObsType: "agent",
	})
	traceID := telemetry.TraceID(spanCtx)
	telemetry.FinishObservation(span, "ok", "gpt-4o-mini", 10, 5, nil)

	if len(traceID) != 32 {
		t.Fatalf("TraceID() = %q (len %d), want 32-char valid hex trace ID", traceID, len(traceID))
	}
	if got := telemetry.TraceID(context.Background()); got != "" {
		t.Fatalf("TraceID(empty ctx) = %q, want empty", got)
	}
}

func TestSetupSharedSingleProviderReceivesADKAndAppSpansAndLogs(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")

	ctx := t.Context()
	recorder := tracetest.NewSpanRecorder()
	logRec := &recordingLogProcessor{}

	prov, err := telemetry.Init(
		ctx,
		telemetry.Options{ServiceName: "vera-shared-provider"},
		telemetry.WithSpanProcessor(recorder),
		telemetry.WithLogProcessor(logRec),
	)
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}

	// Emit both an app observation span and a simulated ADK GenAI span via global TracerProvider.
	rootCtx, rootSpan := telemetry.StartObservation(ctx, telemetry.TraceMeta{
		Name:      "app.handle_turn",
		SessionID: "sess-1",
		ObsType:   "agent",
	})
	_, adkSpan := otel.Tracer("gcp.vertex.agent").Start(rootCtx, "call_llm")
	adkSpan.End()
	telemetry.FinishObservation(rootSpan, "done", "gpt-4o", 20, 12, nil)

	// Emit a log record through global OTel logger provider.
	var rec log.Record
	rec.SetBody(attribute.StringValue("adk debug event"))
	otel.Logger("gcp.vertex.agent").Emit(rootCtx, rec)

	prov.ForceFlush(ctx)

	ended := recorder.Ended()
	var names []string
	var traceIDs []string
	for _, s := range ended {
		names = append(names, s.Name())
		traceIDs = append(traceIDs, s.SpanContext().TraceID().String())
	}

	if !slices.Contains(names, "app.handle_turn") {
		t.Fatalf("expected app span in recorder, got %v", names)
	}
	if !slices.Contains(names, "call_llm") {
		t.Fatalf("expected ADK span in recorder, got %v", names)
	}
	if len(traceIDs) < 2 || traceIDs[0] != traceIDs[1] {
		t.Fatalf("expected ADK child span and app root span to share trace ID, got %v", traceIDs)
	}
	if logRec.count() != 1 {
		t.Fatalf("log processor count = %d, want 1", logRec.count())
	}

	if err := prov.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}
}

func TestLangfuseSpanFilterDropsNoisyDriversPreservesGenAIAndAppSpans(t *testing.T) {
	ctx := t.Context()
	recorder := tracetest.NewSpanRecorder()
	filtered := telemetry.NewLangfuseSpanFilter(recorder)

	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(filtered))
	defer func() { _ = tp.Shutdown(ctx) }()

	// Noisy driver spans should be dropped.
	_, s1 := tp.Tracer("github.com/exaring/otelpgx").Start(ctx, "pool.acquire")
	s1.End()
	_, s2 := tp.Tracer("pgx/v5").Start(ctx, "SELECT 1")
	s2.End()
	_, s3 := tp.Tracer("go-redis/redis").Start(ctx, "GET session")
	s3.End()

	// Semantic GenAI and app spans must be preserved.
	_, s4 := tp.Tracer("gcp.vertex.agent").Start(ctx, "invocation")
	s4.End()
	_, s5 := tp.Tracer("vera").Start(ctx, "assistant.reply")
	s5.End()

	if err := tp.ForceFlush(ctx); err != nil {
		t.Fatalf("ForceFlush failed: %v", err)
	}

	var got []string
	for _, s := range recorder.Ended() {
		got = append(got, s.Name())
	}
	want := []string{"invocation", "assistant.reply"}
	if !slices.Equal(got, want) {
		t.Fatalf("filtered spans = %v, want %v", got, want)
	}
}

func TestBuildOTLPConfigAndLangfuseClient(t *testing.T) {
	ep, hdrs, target := telemetry.BuildOTLPConfig(telemetry.Options{
		LangfuseBaseURL:   "https://cloud.langfuse.com/",
		LangfusePublicKey: "pk-lf-test",
		LangfuseSecretKey: "sk-lf-test",
	})
	if target != "langfuse_otlp" {
		t.Fatalf("target = %q, want langfuse_otlp", target)
	}
	if ep != "https://cloud.langfuse.com/api/public/otel/v1/traces" {
		t.Fatalf("endpoint = %q", ep)
	}
	if hdrs["Authorization"] == "" {
		t.Fatal("expected Basic Authorization header for Langfuse OTLP")
	}

	if got := hdrs["x-langfuse-ingestion-version"]; got != "4" {
		t.Fatalf("x-langfuse-ingestion-version = %q, want %q", got, "4")
	}

	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if r.URL.Path == "/api/public/v2/datasets" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"ds-lf-123","name":"golden-v2"}`))
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := telemetry.NewLangfuseClient(srv.URL, "pk-lf-1", "sk-lf-1", srv.Client())
	if !client.Enabled() {
		t.Fatal("expected LangfuseClient to be enabled")
	}

	ctx := t.Context()
	client.PostScore(ctx, telemetry.ScoreInput{
		TraceID:  "0123456789abcdef0123456789abcdef",
		Name:     "quality",
		Value:    0.95,
		DataType: "NUMERIC",
	})
	dsID := client.EnsureDataset(ctx, "golden-v2", "regression suite", map[string]any{"env": "test"})
	if dsID != "ds-lf-123" {
		t.Fatalf("EnsureDataset id = %q, want ds-lf-123", dsID)
	}
	client.UpsertDatasetItem(ctx, "golden-v2", "item-1", "hello", "hi", nil)
	client.CreateDatasetRunItem(ctx, "run-1", "item-1", "0123456789abcdef0123456789abcdef", "nightly", nil)

	mu.Lock()
	gotPaths := slices.Clone(paths)
	mu.Unlock()

	wantPaths := []string{
		"/api/public/scores",
		"/api/public/v2/datasets",
		"/api/public/dataset-items",
		"/api/public/dataset-run-items",
	}
	if !slices.Equal(gotPaths, wantPaths) {
		t.Fatalf("Langfuse REST paths = %v, want %v", gotPaths, wantPaths)
	}
}

func TestExperimentMetadataPropagatesAcrossFilteredSpans(t *testing.T) {
	ctx := t.Context()
	recorder := tracetest.NewSpanRecorder()
	filtered := telemetry.NewLangfuseSpanFilter(recorder)
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(filtered))
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	defer func() {
		otel.SetTracerProvider(prev)
		_ = tp.Shutdown(ctx)
	}()

	expCtx, rootSpan := telemetry.StartObservation(ctx, telemetry.TraceMeta{
		Name:    "eval-case-c1",
		ObsType: "agent",
		Input:   "test input",
		Experiment: &telemetry.ExperimentMeta{
			ID:        "run-abc",
			Name:      "cand-run-abc",
			DatasetID: "ds-lf-123",
			ItemID:    "item-1",
		},
	})
	expectedRootSpanID := rootSpan.SpanContext().SpanID().String()

	// Noisy driver span still dropped even inside experiment context.
	_, noisySpan := otel.Tracer("github.com/exaring/otelpgx").Start(expCtx, "pool.acquire")
	noisySpan.End()

	// Semantic child span inherits langfuse.experiment.* attributes.
	_, childSpan := telemetry.StartChildObservation(expCtx, "pre-llm-prepare", "span", "", "")
	telemetry.FinishChildObservation(childSpan, "ok", nil)
	telemetry.FinishAgentObservation(rootSpan, "done", "deepseek-v4.1-flash", 100, 20, nil)

	if err := tp.ForceFlush(ctx); err != nil {
		t.Fatalf("ForceFlush failed: %v", err)
	}

	ended := recorder.Ended()
	if len(ended) != 2 {
		t.Fatalf("expected 2 non-noisy spans, got %d", len(ended))
	}
	for _, s := range ended {
		attrMap := make(map[string]string)
		hasGenAITokens := false
		for _, kv := range s.Attributes() {
			k := string(kv.Key)
			if strings.HasPrefix(k, "langfuse.experiment.") {
				attrMap[k] = kv.Value.AsString()
			}
			if k == "gen_ai.usage.input_tokens" || k == "gen_ai.usage.output_tokens" {
				hasGenAITokens = true
			}
		}
		if hasGenAITokens {
			t.Fatalf("span %s unexpectedly set gen_ai.usage.*; should use vera.usage.* on agent root", s.Name())
		}
		if attrMap["langfuse.experiment.id"] != "run-abc" ||
			attrMap["langfuse.experiment.name"] != "cand-run-abc" ||
			attrMap["langfuse.experiment.dataset.id"] != "ds-lf-123" ||
			attrMap["langfuse.experiment.item.id"] != "item-1" ||
			attrMap["langfuse.experiment.item.root_observation_id"] != expectedRootSpanID {
			t.Fatalf("span %s missing expected experiment attrs: %+v (want root=%s)", s.Name(), attrMap, expectedRootSpanID)
		}
	}
}
