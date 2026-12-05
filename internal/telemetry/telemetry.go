package telemetry

import (
	"cmp"
	"context"
	"encoding/base64"
	"fmt"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.34.0"
	"go.opentelemetry.io/otel/trace"
	adktelemetry "google.golang.org/adk/v2/telemetry"
)

// Options configures OpenTelemetry tracing and optional OTLP / Langfuse export.
type Options struct {
	ServiceName       string
	OTLPEndpoint      string
	OTLPHeaders       string
	LangfuseBaseURL   string
	LangfusePublicKey string
	LangfuseSecretKey string
}

type setupConfig struct {
	spanProcessors []sdktrace.SpanProcessor
	logProcessors  []sdklog.Processor
}

// SetupOption customizes telemetry initialization (e.g., attaching ADK REST debug processors).
type SetupOption func(*setupConfig)

// WithSpanProcessor registers one or more additional OpenTelemetry SpanProcessors
// on the single shared ADK TracerProvider.
func WithSpanProcessor(processors ...sdktrace.SpanProcessor) SetupOption {
	return func(cfg *setupConfig) {
		for _, p := range processors {
			if p != nil {
				cfg.spanProcessors = append(cfg.spanProcessors, p)
			}
		}
	}
}

// WithLogProcessor registers one or more additional OpenTelemetry LogProcessors
// on the single shared ADK LoggerProvider.
func WithLogProcessor(processors ...sdklog.Processor) SetupOption {
	return func(cfg *setupConfig) {
		for _, p := range processors {
			if p != nil {
				cfg.logProcessors = append(cfg.logProcessors, p)
			}
		}
	}
}

// Provider wraps the configured ADK OpenTelemetry providers and optional Langfuse REST client.
type Provider struct {
	adkProviders  *adktelemetry.Providers
	exportTarget  string
	exportEnabled bool
	langfuse      *LangfuseClient
}

// ExportTarget returns a safe label describing the active OTLP export target
// (e.g. "langfuse_otlp", "otlp_http", or "local_only").
func (p *Provider) ExportTarget() string {
	if p == nil || !p.exportEnabled {
		return "local_only"
	}
	return p.exportTarget
}

// ADKProviders returns the underlying ADK telemetry providers bundle.
func (p *Provider) ADKProviders() *adktelemetry.Providers {
	if p == nil {
		return nil
	}
	return p.adkProviders
}

// TracerProvider returns the configured single OpenTelemetry TracerProvider.
func (p *Provider) TracerProvider() *sdktrace.TracerProvider {
	if p == nil || p.adkProviders == nil {
		return nil
	}
	return p.adkProviders.TracerProvider
}

// LoggerProvider returns the configured OpenTelemetry LoggerProvider, if any.
func (p *Provider) LoggerProvider() *sdklog.LoggerProvider {
	if p == nil || p.adkProviders == nil {
		return nil
	}
	return p.adkProviders.LoggerProvider
}

// Langfuse returns the configured Langfuse REST helper client.
func (p *Provider) Langfuse() *LangfuseClient {
	if p == nil {
		return nil
	}
	return p.langfuse
}

// BuildOTLPConfig resolves the OTLP endpoint and headers from generic OTLP or Langfuse env settings.
func BuildOTLPConfig(opt Options) (endpoint string, headers map[string]string, target string) {
	headers = make(map[string]string)
	for pair := range strings.SplitSeq(opt.OTLPHeaders, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(pair), "=")
		if ok && strings.TrimSpace(k) != "" {
			headers[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	if opt.OTLPEndpoint != "" {
		target := "otlp_http"
		if strings.Contains(strings.ToLower(opt.OTLPEndpoint), "langfuse") {
			target = "langfuse_otlp"
			if _, ok := headers["x-langfuse-ingestion-version"]; !ok {
				headers["x-langfuse-ingestion-version"] = "4"
			}
		}
		return opt.OTLPEndpoint, headers, target
	}
	if opt.LangfuseBaseURL != "" && opt.LangfusePublicKey != "" && opt.LangfuseSecretKey != "" {
		base := strings.TrimRight(opt.LangfuseBaseURL, "/")
		endpoint = base + "/api/public/otel/v1/traces"
		auth := base64.StdEncoding.EncodeToString([]byte(opt.LangfusePublicKey + ":" + opt.LangfuseSecretKey))
		headers["Authorization"] = "Basic " + auth
		if _, ok := headers["x-langfuse-ingestion-version"]; !ok {
			headers["x-langfuse-ingestion-version"] = "4"
		}
		return endpoint, headers, "langfuse_otlp"
	}
	return "", headers, "local_only"
}

// Init configures global OpenTelemetry tracing, logging, and propagation exclusively
// through google.golang.org/adk/v2/telemetry so ADK and Vera share a single TracerProvider.
func Init(ctx context.Context, opt Options, extra ...SetupOption) (*Provider, error) {
	var cfg setupConfig
	for _, fn := range extra {
		if fn != nil {
			fn(&cfg)
		}
	}

	serviceName := cmp.Or(strings.TrimSpace(opt.ServiceName), "vera")
	res := resource.NewSchemaless(semconv.ServiceName(serviceName))

	spanProcessors := make([]sdktrace.SpanProcessor, 0, len(cfg.spanProcessors)+1)
	spanProcessors = append(spanProcessors, cfg.spanProcessors...)

	endpoint, headers, target := BuildOTLPConfig(opt)
	if endpoint != "" {
		httpOpts := []otlptracehttp.Option{otlptracehttp.WithEndpointURL(endpoint)}
		if len(headers) > 0 {
			httpOpts = append(httpOpts, otlptracehttp.WithHeaders(headers))
		}
		exp, err := otlptracehttp.New(ctx, httpOpts...)
		if err != nil {
			return nil, fmt.Errorf("create otlp trace exporter: %w", err)
		}
		batchProc := sdktrace.NewBatchSpanProcessor(exp)
		if target == "langfuse_otlp" {
			// Filter noisy low-level database/cache driver spans (e.g. otelpgx pool.acquire/INSERT)
			// so Langfuse trace trees only show semantic agent, retriever, tool, and eval spans.
			spanProcessors = append(spanProcessors, NewLangfuseSpanFilter(batchProc))
		} else {
			spanProcessors = append(spanProcessors, batchProc)
		}
	}

	// adk-go/telemetry/setup_otel.go leaves TracerProvider == nil when no tracerProvider
	// or spanProcessors are supplied. Always pass at least a lightweight no-op processor
	// so adktelemetry.New constructs a real TracerProvider and TraceID(ctx) stays valid.
	if len(spanProcessors) == 0 {
		spanProcessors = append(spanProcessors, noopSpanProcessor{})
	}

	adkOpts := []adktelemetry.Option{
		adktelemetry.WithResource(res),
		adktelemetry.WithSpanProcessors(spanProcessors...),
	}
	if len(cfg.logProcessors) > 0 {
		adkOpts = append(adkOpts, adktelemetry.WithLogRecordProcessors(cfg.logProcessors...))
	}

	providers, err := adktelemetry.New(ctx, adkOpts...)
	if err != nil {
		return nil, fmt.Errorf("init adk telemetry: %w", err)
	}
	providers.SetGlobalOtelProviders()
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	return &Provider{
		adkProviders:  providers,
		exportTarget:  target,
		exportEnabled: endpoint != "",
		langfuse:      NewLangfuseClient(opt.LangfuseBaseURL, opt.LangfusePublicKey, opt.LangfuseSecretKey),
	}, nil
}

// ForceFlush flushes pending spans and log records immediately
// (used after eval experiment runs before linking dataset items).
func (p *Provider) ForceFlush(ctx context.Context) {
	if p == nil || p.adkProviders == nil {
		return
	}
	if p.adkProviders.TracerProvider != nil {
		_ = p.adkProviders.TracerProvider.ForceFlush(ctx)
	}
	if p.adkProviders.LoggerProvider != nil {
		_ = p.adkProviders.LoggerProvider.ForceFlush(ctx)
	}
}

// Shutdown flushes and stops all underlying ADK OpenTelemetry providers.
func (p *Provider) Shutdown(ctx context.Context) error {
	if p == nil || p.adkProviders == nil {
		return nil
	}
	return p.adkProviders.Shutdown(ctx)
}

// TraceID returns the active trace ID from ctx, or empty string if unsampled/absent.
func TraceID(ctx context.Context) string {
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return ""
	}
	return sc.TraceID().String()
}

// NewLangfuseSpanFilter wraps next so noisy database/cache driver spans
// (otelpgx, pgx, redis) are dropped before OTLP export to Langfuse.
func NewLangfuseSpanFilter(next sdktrace.SpanProcessor) sdktrace.SpanProcessor {
	if next == nil {
		return noopSpanProcessor{}
	}
	return &langfuseSpanFilterProcessor{next: next}
}

type noopSpanProcessor struct{}

func (noopSpanProcessor) OnStart(context.Context, sdktrace.ReadWriteSpan) {}
func (noopSpanProcessor) OnEnd(sdktrace.ReadOnlySpan)                     {}
func (noopSpanProcessor) Shutdown(context.Context) error                  { return nil }
func (noopSpanProcessor) ForceFlush(context.Context) error                { return nil }

type langfuseSpanFilterProcessor struct {
	next sdktrace.SpanProcessor
}

func (p *langfuseSpanFilterProcessor) OnStart(parent context.Context, s sdktrace.ReadWriteSpan) {
	if s == nil || isNoisyDriverSpan(s.InstrumentationScope().Name) {
		return
	}
	if exp, ok := experimentContextFrom(parent); ok {
		s.SetAttributes(experimentAttributes(exp)...)
	}
	p.next.OnStart(parent, s)
}

func (p *langfuseSpanFilterProcessor) OnEnd(s sdktrace.ReadOnlySpan) {
	if s == nil || isNoisyDriverSpan(s.InstrumentationScope().Name) {
		return
	}
	p.next.OnEnd(s)
}

func (p *langfuseSpanFilterProcessor) Shutdown(ctx context.Context) error {
	return p.next.Shutdown(ctx)
}

func (p *langfuseSpanFilterProcessor) ForceFlush(ctx context.Context) error {
	return p.next.ForceFlush(ctx)
}

func isNoisyDriverSpan(scopeName string) bool {
	s := strings.ToLower(scopeName)
	return strings.Contains(s, "otelpgx") || strings.Contains(s, "pgx") || strings.Contains(s, "redis")
}
