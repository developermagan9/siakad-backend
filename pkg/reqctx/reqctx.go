// Package reqctx carries request metadata (trace ID, client IP, user agent) through the context so
// services can write audit entries without depending on net/http.
package reqctx

import "context"

type key int

const (
	traceIDKey key = iota
	clientIPKey
	userAgentKey
)

func WithTraceID(ctx context.Context, v string) context.Context {
	return context.WithValue(ctx, traceIDKey, v)
}

func WithClientIP(ctx context.Context, v string) context.Context {
	return context.WithValue(ctx, clientIPKey, v)
}

func WithUserAgent(ctx context.Context, v string) context.Context {
	return context.WithValue(ctx, userAgentKey, v)
}

func TraceID(ctx context.Context) string   { return str(ctx, traceIDKey) }
func ClientIP(ctx context.Context) string  { return str(ctx, clientIPKey) }
func UserAgent(ctx context.Context) string { return str(ctx, userAgentKey) }

func str(ctx context.Context, k key) string {
	v, _ := ctx.Value(k).(string)
	return v
}

// Detached returns a background context that keeps the request metadata but not its cancellation,
// for work that must outlive the request (e.g. sending an email).
func Detached(ctx context.Context) context.Context {
	out := context.Background()
	out = WithTraceID(out, TraceID(ctx))
	out = WithClientIP(out, ClientIP(ctx))
	out = WithUserAgent(out, UserAgent(ctx))
	return out
}
