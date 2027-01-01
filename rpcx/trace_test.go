package rpcx

import (
	"context"
	"testing"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/kitex/pkg/endpoint"
	"github.com/oekit/kitex/kitexmeta"
	"github.com/oekit/tracing/traceid"
	oteltrace "go.opentelemetry.io/otel/trace"
)

const (
	oekitTraceID   = "0123456789abcdef0123456789abcdef"
	spanTraceIDHex = "4bf92f3577b34da6a3ce929d0e0e4736"
)

// spanCtx 构造带有效 OTel span 的 ctx；spanID 零值用于「只有 TraceID」边界。
func spanCtx(t *testing.T, traceIDHex string, withSpanID bool) context.Context {
	t.Helper()
	tid, err := oteltrace.TraceIDFromHex(traceIDHex)
	if err != nil {
		t.Fatal(err)
	}
	var sid oteltrace.SpanID
	if withSpanID {
		sid = oteltrace.SpanID{0x01}
	}
	sc := oteltrace.NewSpanContext(oteltrace.SpanContextConfig{
		TraceID:    tid,
		SpanID:     sid,
		TraceFlags: oteltrace.FlagsSampled,
	})
	return oteltrace.ContextWithSpanContext(context.Background(), sc)
}

// captureEndpoint 返回把收到的 ctx 记到 got 的 endpoint。
func captureEndpoint(got *context.Context) endpoint.Endpoint {
	return func(ctx context.Context, req, resp interface{}) error {
		*got = ctx
		return nil
	}
}

func runMiddleware(t *testing.T, mw endpoint.Middleware, ctx context.Context) context.Context {
	t.Helper()
	var got context.Context
	if err := mw(captureEndpoint(&got))(ctx, nil, nil); err != nil {
		t.Fatal(err)
	}
	return got
}

// clientTraceMiddleware 按生产路径装配：WithTraceMiddleware 把 traceExtractor
// 交给 kitexmeta 的注入机器（WithMetaKeyExtractors）。
func clientTraceMiddleware() endpoint.Middleware {
	return kitexmeta.WithMetaKeyExtractors(traceExtractor)(context.Background())
}

func TestClientTrace_OekitTraceIDWins(t *testing.T) {
	ctx := spanCtx(t, spanTraceIDHex, true)
	ctx = traceid.ContextWith(ctx, oekitTraceID)

	got := runMiddleware(t, clientTraceMiddleware(), ctx)

	if v, _ := metainfo.GetPersistentValue(got, TraceIDMetaKey); v != oekitTraceID {
		t.Fatalf("persistent %s = %q, want oekit trace_id %q", TraceIDMetaKey, v, oekitTraceID)
	}
}

func TestClientTrace_FallsBackToSpanTrace(t *testing.T) {
	got := runMiddleware(t, clientTraceMiddleware(), spanCtx(t, spanTraceIDHex, true))

	if v, _ := metainfo.GetPersistentValue(got, TraceIDMetaKey); v != spanTraceIDHex {
		t.Fatalf("persistent %s = %q, want span trace ID %q", TraceIDMetaKey, v, spanTraceIDHex)
	}
}

// 透传只需要 TraceID；SpanID 零值的 SpanContext 也应带出 trace_id（与
// traceid.SpanTraceFromContext 的 HasTraceID 判据一致）。
func TestClientTrace_TraceIDWithoutSpanID(t *testing.T) {
	got := runMiddleware(t, clientTraceMiddleware(), spanCtx(t, spanTraceIDHex, false))

	if v, _ := metainfo.GetPersistentValue(got, TraceIDMetaKey); v != spanTraceIDHex {
		t.Fatalf("persistent %s = %q, want span trace ID %q", TraceIDMetaKey, v, spanTraceIDHex)
	}
}

// 两源皆空：extractor 返回 ok=false，kitexmeta 静默跳过——不伪造、不告警
// （告警只针对 ok=true 但键/值为空的装配错误）。
func TestClientTrace_NoTracePassesThrough(t *testing.T) {
	var called bool
	mw := clientTraceMiddleware()
	ep := mw(func(ctx context.Context, req, resp interface{}) error {
		called = true
		if v, ok := metainfo.GetPersistentValue(ctx, TraceIDMetaKey); ok {
			t.Fatalf("unexpected persistent %s = %q", TraceIDMetaKey, v)
		}
		return nil
	})
	if err := ep(context.Background(), nil, nil); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("endpoint not called")
	}
}

func TestServerTraceMiddleware_RestoresFromHeader(t *testing.T) {
	ctx := spanCtx(t, spanTraceIDHex, true)
	ctx = metainfo.WithPersistentValue(ctx, TraceIDMetaKey, oekitTraceID)

	got := runMiddleware(t, ServerTraceMiddleware(), ctx)

	// 头优先于 span：对端已给 trace_id 时不被本进程 span 覆盖。
	if id := traceid.FromContext(got); id != oekitTraceID {
		t.Fatalf("traceid.FromContext = %q, want header %q", id, oekitTraceID)
	}
	if v, ok := metainfo.GetValue(got, TraceIDMetaKey); !ok || v != oekitTraceID {
		t.Fatalf("transient %s = (%q, %v), want (%q, true)", TraceIDMetaKey, v, ok, oekitTraceID)
	}
}

func TestServerTraceMiddleware_FallsBackToSpanTrace(t *testing.T) {
	got := runMiddleware(t, ServerTraceMiddleware(), spanCtx(t, spanTraceIDHex, true))

	if id := traceid.FromContext(got); id != spanTraceIDHex {
		t.Fatalf("traceid.FromContext = %q, want span trace ID %q", id, spanTraceIDHex)
	}
	// span 兜底只进 ctx 与瞬时桶，不进持久桶：不强制向下游转发，由 client 侧重新双源解析。
	if v, ok := metainfo.GetPersistentValue(got, TraceIDMetaKey); ok {
		t.Fatalf("unexpected persistent %s = %q", TraceIDMetaKey, v)
	}
	if v, ok := metainfo.GetValue(got, TraceIDMetaKey); !ok || v != spanTraceIDHex {
		t.Fatalf("transient %s = (%q, %v), want (%q, true)", TraceIDMetaKey, v, ok, spanTraceIDHex)
	}
}

func TestServerTraceMiddleware_NoTracePassesThrough(t *testing.T) {
	got := runMiddleware(t, ServerTraceMiddleware(), context.Background())

	if id := traceid.FromContext(got); id != "" {
		t.Fatalf("traceid.FromContext = %q, want empty", id)
	}
	if v, ok := metainfo.GetValue(got, TraceIDMetaKey); ok {
		t.Fatalf("unexpected transient %s = %q", TraceIDMetaKey, v)
	}
}

func TestTraceIDHeaderFromMeta(t *testing.T) {
	ctx := metainfo.WithPersistentValue(context.Background(), TraceIDMetaKey, oekitTraceID)
	if v := TraceIDHeaderFromMeta(ctx); v != oekitTraceID {
		t.Fatalf("TraceIDHeaderFromMeta = %q, want %q", v, oekitTraceID)
	}
	// 瞬时桶不算「对端传来的头」。
	if v := TraceIDHeaderFromMeta(metainfo.WithValue(context.Background(), TraceIDMetaKey, oekitTraceID)); v != "" {
		t.Fatalf("TraceIDHeaderFromMeta(transient) = %q, want empty", v)
	}
	if v := TraceIDHeaderFromMeta(context.Background()); v != "" {
		t.Fatalf("TraceIDHeaderFromMeta(none) = %q, want empty", v)
	}
}

// 键与 kitexmeta 对齐：本包 extractor 注入的 trace_id，kitexmeta 读得回；
// kitexmeta 写的持久键，TraceIDHeaderFromMeta 读得回。任何一方改键，这里先断。
func TestTraceIDKeyParityWithKitexmeta(t *testing.T) {
	got := runMiddleware(t, clientTraceMiddleware(), traceid.ContextWith(context.Background(), oekitTraceID))
	if v := kitexmeta.TraceIDFromContext(got); v != oekitTraceID {
		t.Fatalf("kitexmeta.TraceIDFromContext(rpcx-injected) = %q, want %q", v, oekitTraceID)
	}

	rev := kitexmeta.WithPersistentMeta(context.Background(), "x-trace-id", oekitTraceID)
	if v := TraceIDHeaderFromMeta(rev); v != oekitTraceID {
		t.Fatalf("TraceIDHeaderFromMeta(kitexmeta-written) = %q, want %q", v, oekitTraceID)
	}
}
