package rpcx

import (
	"context"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/kitex/pkg/endpoint"
	"github.com/oekit/tracing/traceid"
)

// Kitex 边界 oekit trace_id 透传（trace P1，trace-audit-report #1/#2）：
// oekit hmw 产出的 trace_id 只在 HTTP 进程内有效，kitexotel suite 只传
// traceparent/tracestate/baggage（OTel），不传 X-Trace-Id——主链路 trace_id
// 断在第一跳 RPC，NATS 事件 TraceID 因此恒空。本文件用 TTHeader 持久
// metainfo 把 trace_id 带过 Kitex 边界，并在两端做 OTel span 双源兜底：
//
//   - client 侧：ctx 有 oekit trace_id → 持久头下发；无则回退 OTel span 的
//     trace ID（kitexotel suite 已开 OTel span 时两套 ID 经此对齐）；
//   - server 侧：持久头恢复 ctx；无则回退 server span 的 trace ID。
//
// TTHeader 传输已由 kitexotel suite 启用（持久 metainfo 上线的必要条件）；
// metainfo 用 bytedance/gopkg/cloud/metainfo（suite 同款依赖）。
//
// 与根模块 kitexmeta 的边界：两者客户端注入同键（x-trace-id）同桶（持久
// metainfo），线上互通。kitexmeta 是通用 metainfo 桥（业务键 extractor、读侧
// ctx 键优先、无服务端中间件）；本文件只管 trace_id，多出两件事：① OTel span
// TraceID 兜底（hmw 入口之外的主链路靠它接上）；② 服务端中间件把头自动恢复
// 进 ctx，且头优先于本进程 span。OTel span → trace_id 的解析委托
// traceid.SpanTraceFromContext（trace_id 真相源归 traceid 包，判据 HasTraceID：
// 透传只需 TraceID，不要求 SpanID）。

// TraceIDMetaKey TTHeader 持久 metainfo 键（对齐 hmw 的 X-Trace-Id 语义）。
const TraceIDMetaKey = "x-trace-id"

// resolveTraceID trace_id 双源解析：oekit ctx value 优先，OTel span 兜底。
func resolveTraceID(ctx context.Context) string {
	if id := traceid.FromContext(ctx); id != "" {
		return id
	}
	id, _ := traceid.SpanTraceFromContext(ctx)
	return id
}

// ClientTraceMiddleware 出站中间件：把 trace_id 打进 TTHeader 持久 metainfo。
// 无 trace_id（两源皆空）时原样放行——不伪造。
func ClientTraceMiddleware() endpoint.Middleware {
	return func(next endpoint.Endpoint) endpoint.Endpoint {
		return func(ctx context.Context, req, resp interface{}) error {
			if id := resolveTraceID(ctx); id != "" {
				ctx = metainfo.WithPersistentValue(ctx, TraceIDMetaKey, id)
			}
			return next(ctx, req, resp)
		}
	}
}

// ServerTraceMiddleware 入站中间件：从 TTHeader 持久 metainfo 恢复 trace_id 进 ctx。
// 头优先于本进程 span。span 兜底只进 ctx 与瞬时桶、不进持久桶：不强制向下游
// 转发，由 client 中间件重新双源解析。
func ServerTraceMiddleware() endpoint.Middleware {
	return func(next endpoint.Endpoint) endpoint.Endpoint {
		return func(ctx context.Context, req, resp interface{}) error {
			id := TraceIDHeaderFromMeta(ctx)
			if id == "" {
				id, _ = traceid.SpanTraceFromContext(ctx)
			}
			if id != "" {
				ctx = traceid.ContextWith(ctx, id)
				ctx = metainfo.WithValue(ctx, TraceIDMetaKey, id)
			}
			return next(ctx, req, resp)
		}
	}
}

// TraceIDHeaderFromMeta 读 TTHeader 持久 metainfo 里的 trace_id（空 = 未传）。
func TraceIDHeaderFromMeta(ctx context.Context) string {
	v, _ := metainfo.GetPersistentValue(ctx, TraceIDMetaKey)
	return v
}
