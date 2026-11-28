package telemetry

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.34.0"
	"go.opentelemetry.io/otel/trace"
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

// Provider wraps the configured OpenTelemetry tracer provider and optional Langfuse API credentials.
type Provider struct {
	tp                *sdktrace.TracerProvider
	exportTarget      string
	exportEnabled     bool
	langfuseEnabled   bool
	langfuseBaseURL   string
	langfusePublicKey string
	langfuseSecretKey string
}

// ExportTarget returns a safe label describing the active OTLP export target (e.g. "langfuse_otlp", "otlp_http", or "local_only").
func (p *Provider) ExportTarget() string {
	if p == nil || !p.exportEnabled {
		return "local_only"
	}
	return p.exportTarget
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
		return opt.OTLPEndpoint, headers, "otlp_http"
	}
	if opt.LangfuseBaseURL != "" && opt.LangfusePublicKey != "" && opt.LangfuseSecretKey != "" {
		base := strings.TrimRight(opt.LangfuseBaseURL, "/")
		endpoint = base + "/api/public/otel/v1/traces"
		auth := base64.StdEncoding.EncodeToString([]byte(opt.LangfusePublicKey + ":" + opt.LangfuseSecretKey))
		headers["Authorization"] = "Basic " + auth
		return endpoint, headers, "langfuse_otlp"
	}
	return "", headers, "local_only"
}

// Setup configures global OpenTelemetry tracing and propagation.
func Setup(ctx context.Context, opt Options) (*Provider, error) {
	serviceName := opt.ServiceName
	if serviceName == "" {
		serviceName = "vera"
	}
	res, err := resource.New(ctx,
		resource.WithAttributes(semconv.ServiceName(serviceName)),
	)
	if err != nil {
		return nil, fmt.Errorf("create otel resource: %w", err)
	}

	opts := []sdktrace.TracerProviderOption{
		sdktrace.WithResource(res),
	}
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
		opts = append(opts, sdktrace.WithBatcher(exp))
	}

	tp := sdktrace.NewTracerProvider(opts...)
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	return &Provider{
		tp:                tp,
		exportTarget:      target,
		exportEnabled:     endpoint != "",
		langfuseEnabled:   opt.LangfuseBaseURL != "" && opt.LangfusePublicKey != "" && opt.LangfuseSecretKey != "",
		langfuseBaseURL:   normalizeBaseURL(opt.LangfuseBaseURL),
		langfusePublicKey: opt.LangfusePublicKey,
		langfuseSecretKey: opt.LangfuseSecretKey,
	}, nil
}

// ForceFlush flushes pending OTLP spans immediately (used after eval experiment runs before linking dataset items).
func (p *Provider) ForceFlush(ctx context.Context) {
	if p == nil || p.tp == nil {
		return
	}
	_ = p.tp.ForceFlush(ctx)
}

// Shutdown flushes and stops the tracer provider.
func (p *Provider) Shutdown(ctx context.Context) error {
	if p == nil || p.tp == nil {
		return nil
	}
	return p.tp.Shutdown(ctx)
}

// TraceID returns the active trace ID from ctx, or empty string if unsampled/absent.
func TraceID(ctx context.Context) string {
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return ""
	}
	return sc.TraceID().String()
}
