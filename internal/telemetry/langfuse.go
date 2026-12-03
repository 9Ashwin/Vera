package telemetry

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const tracerName = "vera"

// TraceMeta describes standard Langfuse-compatible OpenTelemetry trace attributes.
type TraceMeta struct {
	Name      string
	SessionID string
	UserID    string
	Input     string
	Tags      []string
	ObsType   string // agent | generation | retriever | tool | evaluator
	ModelName string
}

// StartObservation starts a nested OpenTelemetry span annotated with Langfuse OTLP semantic attributes.
func StartObservation(ctx context.Context, meta TraceMeta) (context.Context, trace.Span) {
	attrs := make([]attribute.KeyValue, 0, 10)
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
	return otel.Tracer(tracerName).Start(ctx, spanName, trace.WithAttributes(attrs...))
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
	c.postJSON(ctx, "/api/public/scores", in)
}

// EnsureDataset idempotently creates or updates a Langfuse Dataset.
func (c *LangfuseClient) EnsureDataset(ctx context.Context, name, description string, metadata map[string]any) {
	if c == nil || !c.enabled || name == "" {
		return
	}
	c.postJSON(ctx, "/api/public/v2/datasets", map[string]any{
		"name":        name,
		"description": description,
		"metadata":    metadata,
	})
}

// UpsertDatasetItem idempotently syncs a single golden evaluation case into a Langfuse Dataset.
func (c *LangfuseClient) UpsertDatasetItem(ctx context.Context, datasetName, itemID string, input, expectedOutput any, metadata map[string]any) {
	if c == nil || !c.enabled || datasetName == "" || itemID == "" {
		return
	}
	c.postJSON(ctx, "/api/public/dataset-items", map[string]any{
		"id":             itemID,
		"datasetName":    datasetName,
		"input":          input,
		"expectedOutput": expectedOutput,
		"metadata":       metadata,
	})
}

// CreateDatasetRunItem links an executed Langfuse Trace to a Dataset Item under a named Experiment Run.
func (c *LangfuseClient) CreateDatasetRunItem(ctx context.Context, runName, datasetItemID, traceID, runDescription string, metadata map[string]any) {
	if c == nil || !c.enabled || runName == "" || datasetItemID == "" || traceID == "" {
		return
	}
	c.postJSON(ctx, "/api/public/dataset-run-items", map[string]any{
		"runName":        runName,
		"runDescription": runDescription,
		"datasetItemId":  datasetItemID,
		"traceId":        traceID,
		"metadata":       metadata,
	})
}

func (c *LangfuseClient) postJSON(ctx context.Context, path string, body any) {
	payload, err := json.Marshal(body)
	if err != nil {
		return
	}
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, c.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(c.publicKey+":"+c.secretKey)))

	hc := c.client
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err == nil && resp != nil {
		_ = resp.Body.Close()
	}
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

// EnsureDataset idempotently creates or updates a Langfuse Dataset.
func (p *Provider) EnsureDataset(ctx context.Context, name, description string, metadata map[string]any) {
	if p == nil || p.langfuse == nil {
		return
	}
	p.langfuse.EnsureDataset(ctx, name, description, metadata)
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
