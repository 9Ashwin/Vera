package telemetry

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const tracerName = "vera"

// ExperimentMeta configures Langfuse v4 native OTel experiment tracking attributes.
type ExperimentMeta struct {
	ID                string
	Name              string
	Description       string
	DatasetID         string
	ItemID            string
	RootObservationID string
}

type experimentCtxKey struct{}

// WithExperimentContext binds active Langfuse v4 experiment metadata into ctx so child spans
// inherit matching experiment, dataset, item, and root observation identifiers.
func WithExperimentContext(ctx context.Context, exp ExperimentMeta) context.Context {
	return context.WithValue(ctx, experimentCtxKey{}, exp)
}

func experimentContextFrom(ctx context.Context) (ExperimentMeta, bool) {
	if ctx == nil {
		return ExperimentMeta{}, false
	}
	exp, ok := ctx.Value(experimentCtxKey{}).(ExperimentMeta)
	if !ok || exp.ID == "" || exp.ItemID == "" {
		return ExperimentMeta{}, false
	}
	return exp, true
}

func experimentAttributes(exp ExperimentMeta) []attribute.KeyValue {
	attrs := make([]attribute.KeyValue, 0, 6)
	if exp.ID != "" {
		attrs = append(attrs, attribute.String("langfuse.experiment.id", exp.ID))
	}
	if exp.Name != "" {
		attrs = append(attrs, attribute.String("langfuse.experiment.name", exp.Name))
	}
	if exp.Description != "" {
		attrs = append(attrs, attribute.String("langfuse.experiment.description", exp.Description))
	}
	if exp.DatasetID != "" {
		attrs = append(attrs, attribute.String("langfuse.experiment.dataset.id", exp.DatasetID))
	}
	if exp.ItemID != "" {
		attrs = append(attrs, attribute.String("langfuse.experiment.item.id", exp.ItemID))
	}
	if exp.RootObservationID != "" {
		attrs = append(attrs, attribute.String("langfuse.experiment.item.root_observation_id", exp.RootObservationID))
	}
	return attrs
}

// TraceMeta describes standard Langfuse-compatible OpenTelemetry trace attributes.
type TraceMeta struct {
	Name       string
	SessionID  string
	UserID     string
	Input      string
	Tags       []string
	ObsType    string // agent | generation | retriever | tool | evaluator
	ModelName  string
	Experiment *ExperimentMeta
}

// StartObservation starts a nested OpenTelemetry span annotated with Langfuse OTLP semantic attributes.
func StartObservation(ctx context.Context, meta TraceMeta) (context.Context, trace.Span) {
	attrs := make([]attribute.KeyValue, 0, 12)
	if meta.Name != "" {
		attrs = append(attrs, attribute.String("langfuse.trace.name", meta.Name))
	}
	if meta.SessionID != "" {
		attrs = append(attrs, attribute.String("langfuse.session.id", meta.SessionID))
	}
	if meta.UserID != "" {
		attrs = append(attrs, attribute.String("langfuse.user.id", meta.UserID))
	}
	if len(meta.Tags) > 0 {
		attrs = append(attrs, attribute.StringSlice("langfuse.trace.tags", meta.Tags))
	}
	if meta.ObsType != "" {
		attrs = append(attrs, attribute.String("langfuse.observation.type", meta.ObsType))
	}
	if meta.ModelName != "" {
		attrs = append(attrs,
			attribute.String("gen_ai.request.model", meta.ModelName),
			attribute.String("langfuse.observation.model.name", meta.ModelName),
		)
	}
	if meta.Input != "" {
		attrs = append(attrs,
			attribute.String("langfuse.trace.input", meta.Input),
			attribute.String("langfuse.observation.input", meta.Input),
		)
	}

	spanName := cmp.Or(meta.Name, "vera.observation")
	spanCtx, span := otel.Tracer(tracerName).Start(ctx, spanName, trace.WithAttributes(attrs...))
	if meta.Experiment != nil && meta.Experiment.ID != "" && meta.Experiment.ItemID != "" {
		exp := *meta.Experiment
		if exp.RootObservationID == "" && span.SpanContext().IsValid() {
			exp.RootObservationID = span.SpanContext().SpanID().String()
		}
		span.SetAttributes(experimentAttributes(exp)...)
		spanCtx = WithExperimentContext(spanCtx, exp)
	}
	return spanCtx, span
}

// StartChildObservation starts a child span (e.g. retriever, evaluator, generation) without overwriting root trace input/name.
func StartChildObservation(ctx context.Context, spanName, obsType, input, modelName string) (context.Context, trace.Span) {
	attrs := []attribute.KeyValue{
		attribute.String("langfuse.observation.type", obsType),
	}
	if input != "" {
		attrs = append(attrs, attribute.String("langfuse.observation.input", input))
	}
	if modelName != "" {
		attrs = append(attrs,
			attribute.String("gen_ai.request.model", modelName),
			attribute.String("langfuse.observation.model.name", modelName),
		)
	}
	return otel.Tracer(tracerName).Start(ctx, spanName, trace.WithAttributes(attrs...))
}

// FinishObservation records output, token usage, model name, and error status before ending span.
func FinishObservation(span trace.Span, output, modelName string, inputTokens, outputTokens int, err error) {
	if span == nil {
		return
	}
	var attrs []attribute.KeyValue
	if output != "" {
		attrs = append(attrs,
			attribute.String("langfuse.trace.output", output),
			attribute.String("langfuse.observation.output", output),
		)
	}
	if modelName != "" {
		attrs = append(attrs,
			attribute.String("gen_ai.request.model", modelName),
			attribute.String("langfuse.observation.model.name", modelName),
		)
	}
	if inputTokens > 0 {
		attrs = append(attrs, attribute.Int("gen_ai.usage.input_tokens", inputTokens))
	}
	if outputTokens > 0 {
		attrs = append(attrs, attribute.Int("gen_ai.usage.output_tokens", outputTokens))
	}
	if len(attrs) > 0 {
		span.SetAttributes(attrs...)
	}
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	} else {
		span.SetStatus(codes.Ok, "")
	}
	span.End()
}

// FinishAgentObservation records output and root-level aggregate usage under vera.usage.*
// so Langfuse v4 does not double-count tokens reported on child ADK generation spans.
func FinishAgentObservation(span trace.Span, output, modelName string, inputTokens, outputTokens int, err error) {
	if span == nil {
		return
	}
	var attrs []attribute.KeyValue
	if output != "" {
		attrs = append(attrs,
			attribute.String("langfuse.trace.output", output),
			attribute.String("langfuse.observation.output", output),
		)
	}
	if modelName != "" {
		attrs = append(attrs,
			attribute.String("gen_ai.request.model", modelName),
			attribute.String("langfuse.observation.model.name", modelName),
		)
	}
	if inputTokens > 0 {
		attrs = append(attrs, attribute.Int("vera.usage.input_tokens", inputTokens))
	}
	if outputTokens > 0 {
		attrs = append(attrs, attribute.Int("vera.usage.output_tokens", outputTokens))
	}
	if len(attrs) > 0 {
		span.SetAttributes(attrs...)
	}
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	} else {
		span.SetStatus(codes.Ok, "")
	}
	span.End()
}

// FinishAgentSpan finishes either a nested child agent span or a root agent span cleanly.
func FinishAgentSpan(span trace.Span, isChild bool, output, modelName string, inputTokens, outputTokens int, err error) {
	if isChild {
		FinishChildObservation(span, output, err)
		return
	}
	FinishAgentObservation(span, output, modelName, inputTokens, outputTokens, err)
}

// FinishChildObservation records child output and ends span without touching root trace output.
func FinishChildObservation(span trace.Span, output string, err error) {
	if span == nil {
		return
	}
	if output != "" {
		span.SetAttributes(attribute.String("langfuse.observation.output", output))
	}
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	} else {
		span.SetStatus(codes.Ok, "")
	}
	span.End()
}

// ScoreInput represents a numeric or boolean quality score attached to a Langfuse trace.
type ScoreInput struct {
	TraceID  string  `json:"traceId"`
	Name     string  `json:"name"`
	Value    float64 `json:"value"`
	DataType string  `json:"dataType,omitzero"` // NUMERIC | BOOLEAN
	Comment  string  `json:"comment,omitzero"`
}

// LangfuseClient sends Dataset and Score REST API requests to Langfuse.
type LangfuseClient struct {
	enabled   bool
	baseURL   string
	publicKey string
	secretKey string
	client    *http.Client
}

// NewLangfuseClient creates a Langfuse REST helper client.
// When baseURL, publicKey, or secretKey is empty, the client operates as a no-op.
func NewLangfuseClient(baseURL, publicKey, secretKey string, httpClient ...*http.Client) *LangfuseClient {
	normBase := normalizeBaseURL(baseURL)
	pub := strings.TrimSpace(publicKey)
	sec := strings.TrimSpace(secretKey)
	hc := http.DefaultClient
	if len(httpClient) > 0 && httpClient[0] != nil {
		hc = httpClient[0]
	}
	return &LangfuseClient{
		enabled:   normBase != "" && pub != "" && sec != "",
		baseURL:   normBase,
		publicKey: pub,
		secretKey: sec,
		client:    hc,
	}
}

// Enabled reports whether Langfuse API credentials are configured.
func (c *LangfuseClient) Enabled() bool {
	return c != nil && c.enabled
}

// PostScore sends a score to Langfuse's /api/public/scores API if Langfuse credentials are configured.
func (c *LangfuseClient) PostScore(ctx context.Context, in ScoreInput) {
	if c == nil || !c.enabled || in.TraceID == "" || in.Name == "" {
		return
	}
	_, _ = c.postJSON(ctx, "/api/public/scores", in)
}

// EnsureDataset idempotently creates or updates a Langfuse Dataset and returns its Langfuse Dataset ID.
func (c *LangfuseClient) EnsureDataset(ctx context.Context, name, description string, metadata map[string]any) string {
	if c == nil || !c.enabled || name == "" {
		return ""
	}
	raw, err := c.postJSON(ctx, "/api/public/v2/datasets", map[string]any{
		"name":        name,
		"description": description,
		"metadata":    metadata,
	})
	if err != nil || len(raw) == 0 {
		return ""
	}
	var out struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(raw, &out) != nil {
		return ""
	}
	return strings.TrimSpace(out.ID)
}

// UpsertDatasetItem idempotently syncs a single golden evaluation case into a Langfuse Dataset.
func (c *LangfuseClient) UpsertDatasetItem(ctx context.Context, datasetName, itemID string, input, expectedOutput any, metadata map[string]any) {
	if c == nil || !c.enabled || datasetName == "" || itemID == "" {
		return
	}
	_, _ = c.postJSON(ctx, "/api/public/dataset-items", map[string]any{
		"id":             itemID,
		"datasetName":    datasetName,
		"input":          input,
		"expectedOutput": expectedOutput,
		"metadata":       metadata,
	})
}

// CreateDatasetRunItem links an executed Langfuse Trace to a Dataset Item under a named Experiment Run.
// Deprecated: Langfuse v4 Cloud groups experiments natively via OTel langfuse.experiment.* span attributes.
func (c *LangfuseClient) CreateDatasetRunItem(ctx context.Context, runName, datasetItemID, traceID, runDescription string, metadata map[string]any) {
	if c == nil || !c.enabled || runName == "" || datasetItemID == "" || traceID == "" {
		return
	}
	_, _ = c.postJSON(ctx, "/api/public/dataset-run-items", map[string]any{
		"runName":        runName,
		"runDescription": runDescription,
		"datasetItemId":  datasetItemID,
		"traceId":        traceID,
		"metadata":       metadata,
	})
}

func (c *LangfuseClient) postJSON(ctx context.Context, path string, body any) ([]byte, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, c.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(c.publicKey+":"+c.secretKey)))

	hc := c.client
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		slog.WarnContext(ctx, "langfuse api request failed", "path", path, "error", err)
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 400 {
		slog.WarnContext(ctx, "langfuse api request rejected",
			"path", path,
			"status", resp.StatusCode,
			"body", strings.TrimSpace(string(raw)))
		return raw, io.ErrUnexpectedEOF
	}
	return raw, nil
}

// LangfuseEnabled reports whether Langfuse API credentials are configured.
func (p *Provider) LangfuseEnabled() bool {
	return p != nil && p.langfuse != nil && p.langfuse.Enabled()
}

// PostScore sends a score to Langfuse's /api/public/scores API if Langfuse credentials are configured.
func (p *Provider) PostScore(ctx context.Context, in ScoreInput) {
	if p == nil || p.langfuse == nil {
		return
	}
	p.langfuse.PostScore(ctx, in)
}

// EnsureDataset idempotently creates or updates a Langfuse Dataset and returns its Dataset ID.
func (p *Provider) EnsureDataset(ctx context.Context, name, description string, metadata map[string]any) string {
	if p == nil || p.langfuse == nil {
		return ""
	}
	return p.langfuse.EnsureDataset(ctx, name, description, metadata)
}

// UpsertDatasetItem idempotently syncs a single golden evaluation case into a Langfuse Dataset.
func (p *Provider) UpsertDatasetItem(ctx context.Context, datasetName, itemID string, input, expectedOutput any, metadata map[string]any) {
	if p == nil || p.langfuse == nil {
		return
	}
	p.langfuse.UpsertDatasetItem(ctx, datasetName, itemID, input, expectedOutput, metadata)
}

// CreateDatasetRunItem links an executed Langfuse Trace to a Dataset Item under a named Experiment Run.
func (p *Provider) CreateDatasetRunItem(ctx context.Context, runName, datasetItemID, traceID, runDescription string, metadata map[string]any) {
	if p == nil || p.langfuse == nil {
		return
	}
	p.langfuse.CreateDatasetRunItem(ctx, runName, datasetItemID, traceID, runDescription, metadata)
}

// normalizeBaseURL trims whitespace and trailing slashes.
func normalizeBaseURL(u string) string {
	return strings.TrimRight(strings.TrimSpace(u), "/")
}
