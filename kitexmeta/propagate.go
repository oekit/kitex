// Package kitexmeta 桥接 kitex transmeta 体系 + traceid(oekit/tracing,
// trace_id 真相源),让 trace_id / 用户身份 / 空间码等业务元数据在 kitex
// server 入口注入到 ctx,通过 kitex client transmeta 自动透传到下游 server。
//
// 设计:
//   - 配合 kitexotel(P2-2 client / P9-1 server): OTel trace + 自定义
//     metainfo 全链路
//   - 配合 traceid(github.com/oekit/tracing/traceid): 业务在 gin/hertz
//     入口调 traceid.ContextWith 即可,无需在每个 RPC client 手动注入
//     ——trace_id 的 ctx 键以 traceid 包为**单一真相源**(本包注入/提取
//     全部委托该包,#198:此前自持私有键与 traceid 键类型不同,经
//     traceid.ContextWith 注入的值永远取不到,链路静默断链)
//   - 通用 metainfo 读写助手(WithPersistentMeta/WithTransientMeta/
//     PersistentMeta/Meta,#461):业务自定义元数据(x-api-key /
//     authorization 等)的注入与读取收口本包,下游无需直连
//     bytedance/gopkg/cloud/metainfo;仍全部委托 metainfo,单一真相源
//     不变(见 metainfo.go 文件头的大小写敏感与空值 no-op 契约)
//
// 官方依据:
//   - https://www.cloudwego.io/zh/docs/kitex/tutorials/framework-exten/transmeta/
//   - kitex/pkg/transmeta 公开 API: MetainfoClientHandler / MetainfoServerHandler
//   - github.com/bytedance/gopkg/cloud/metainfo 公共 API: WithPersistentValue(全链路透传)
//
// 生命周期: Experimental
package kitexmeta

import (
	"context"
	"sync"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/endpoint"
	"github.com/cloudwego/kitex/pkg/transmeta"
	"github.com/cloudwego/kitex/transport"
	"github.com/oekit/logx"
	"github.com/oekit/tracing/traceid"
)

// metaLog 懒解析 logger：SDK 基础包禁止 WithService 硬编码 service name。
var metaLog = logx.Delegating("kitex-meta")

// MetaKeyExtractor 是从 ctx 提取业务 metainfo key-value 的函数。
// 业务可自定义 extractor 把 ekit traceid / 用户身份 / 空间码
// 转成多个 metainfo。
type MetaKeyExtractor func(ctx context.Context) (key, value string, ok bool)

// traceIDMetaKey 是跨进程 trace_id 的 metainfo key。
// 包内固定读取该 key;不读业务可变全局,消除并发改写的数据竞争面
// (2026-09-15 治理轮:原导出可变全局 DefaultMetaKeys 除 [0] 外既不注入
// 也无人读取,已移除;业务自定义 MetaKeyExtractor 时建议沿用 x-* 命名:
// x-trace-id / x-request-id / x-user-id / x-space-code / x-tenant-id)。
const traceIDMetaKey = "x-trace-id"

// ContextWithTraceID 把 trace_id 注入 ctx:直接委托 traceid.ContextWith
// (单一真相源键,#198)——本包与 traceid.ContextWith 完全等价,业务任选;
// 此前经本函数注入的值由 TraceIDFromContext 经同一键读回,行为兼容。
func ContextWithTraceID(ctx context.Context, traceID string) context.Context {
	return traceid.ContextWith(ctx, traceID)
}

// TraceIDFromContext 提取 ctx 里注入的 trace_id。
// 两级来源:① 同进程 traceid.ContextWith(或本包 ContextWithTraceID,二者
// 同键)注入的 ctx key(2026-11-13 #198 修复:原实现读自持私有键,与
// traceid.ContextWith 的键类型不同,业务按包文档经 traceid.ContextWith
// 注入的值永远取不到——链路静默断链);② 跨进程场景 — server 端收到的
// metainfo persistent 值(2026-09-06 e2e 修复:原实现只读①,服务端永远
// 拿不到对端透传的 trace_id;且 metainfo.GetValue 不读 persistent 存储,
// 必须用 GetPersistentValue)。
func TraceIDFromContext(ctx context.Context) string {
	if v := traceid.FromContext(ctx); v != "" {
		return v
	}
	if v, ok := metainfo.GetPersistentValue(ctx, traceIDMetaKey); ok && v != "" {
		return v
	}
	return ""
}

// FromContextExtractor 默认 extractor:提取 ctx 里的 trace_id(经
// TraceIDFromContext:traceid ctx 键 + metainfo persistent 两级来源),
// key 用 "x-trace-id"。
func FromContextExtractor(ctx context.Context) (string, string, bool) {
	if v := TraceIDFromContext(ctx); v != "" {
		return traceIDMetaKey, v, true
	}
	return "", "", false
}

// PropagateMiddlewareBuilder 构造 client.MiddlewareBuilder,每次 RPC
// 调用前把 ekit ctx 里的 metainfo 注入到 kitex outgoing ctx。
//
// 业务用法:
//
//	cli, _ := myservice.NewClient("myservice",
//	    client.WithMiddlewareBuilder(kitexmeta.PropagateMiddlewareBuilder()),
//	    client.WithMetaHandler(transmeta.MetainfoClientHandler),
//	    ...
//	)
//
// 工作机制:
//  1. client middleware 在请求时调 builder,拿到 endpoint.Middleware
//  2. middleware 在 next(ctx, req, resp) 之前,读 ctx 里的 trace_id
//     等 key, 用 metainfo.WithPersistentValue 注入到 ctx
//  3. 注入后的 ctx 传给 next,transmeta.MetainfoClientHandler 在 WriteMeta
//     阶段从 ctx 读 metainfo 写到 outgoing transport header
//  4. 下游 server 收到 header 后,transmeta.MetainfoServerHandler 在
//     ReadMeta 阶段从 transport header 读 metainfo 重新放回 ctx
//  5. 业务在下游 server handler 调 kitexmeta.TraceIDFromContext 拿到
func PropagateMiddlewareBuilder() endpoint.MiddlewareBuilder {
	return func(ctx context.Context) endpoint.Middleware {
		return func(next endpoint.Endpoint) endpoint.Endpoint {
			return func(ctx context.Context, req, resp any) error {
				if key, val, ok := FromContextExtractor(ctx); ok {
					ctx = metainfo.WithPersistentValue(ctx, key, val)
				}
				return next(ctx, req, resp)
			}
		}
	}
}

// WithMetaKeyExtractors 返回带自定义 extractor 列表的 MiddlewareBuilder。
// 业务可注入 user_id / space_code 等:
//
//	cli, _ := myservice.NewClient("myservice",
//	    client.WithMiddlewareBuilder(
//	        kitexmeta.WithMetaKeyExtractors(
//	            func(ctx context.Context) (string, string, bool) {
//	                if v := getUserIDFromCtx(ctx); v != "" {
//	                    return "x-user-id", v, true
//	                }
//	                return "", "", false
//	            },
//	            func(ctx context.Context) (string, string, bool) {
//	                if v := getSpaceCodeFromCtx(ctx); v != "" {
//	                    return "x-space-code", v, true
//	                }
//	                return "", "", false
//	            },
//	        ),
//	    ),
//	)
//
// ⚠️ 两条硬约束（#425）：
//
//  1. **键全链路大小写敏感**：metainfo 的持久桶是逐字节区分大小写的排序切片
//     二分查找，TTHeader 原样传键——服务 A 写 "X-User-Id"、服务 B 读
//     "x-user-id" ⇒ 元数据**静默断链**（链路上无任何错误）。本包自持的
//     x-trace-id 两侧常量一致、无此问题，但业务自定义键（x-user-id /
//     x-space-code 等）把判例交给了手写 extractor ⇒ **建议统一小写**。
//  2. **空值注入是 no-op**：extractor 返回 ok=true 但键或值为空时，上游
//     metainfo.WithPersistentValue **静默不写**——注入无声失败、中间件层
//     零信号（症状是「下游偶尔拿不到用户身份」，极难归因）。本包对这种形态
//     记一次 Warn（每 extractor 一次，不逐请求刷屏）并跳过注入。
func WithMetaKeyExtractors(extractors ...MetaKeyExtractor) endpoint.MiddlewareBuilder {
	// 每个 extractor 一枚 once（#425）：空值注入是**每请求都可能发生**的常态
	// （用户未登录 ⇒ value 为空），逐次 Warn 会刷屏；每 extractor 只报一次，
	// 既留信号又不刷屏。
	onces := make([]sync.Once, len(extractors))
	return func(ctx context.Context) endpoint.Middleware {
		return func(next endpoint.Endpoint) endpoint.Endpoint {
			return func(ctx context.Context, req, resp any) error {
				for i, extract := range extractors {
					k, v, ok := extract(ctx)
					if !ok {
						continue
					}
					// 空键或空值 ⇒ 上游 metainfo.WithPersistentValue 静默
					// no-op（len(k)==0 || len(v)==0 直接不写）——注入无声失败、
					// 中间件层零信号，业务自定义键会静默断链。留一条 Warn
					// （#425）：这是「装配期就写错了」的信号，不是运行期故障。
					if k == "" || v == "" {
						onces[i].Do(func() {
							metaLog.Warn(
								"kitexmeta: extractor 返回空键或空值，metainfo 注入是 no-op（该键不会透传到下游）",
								"extractor_index", i, "key", k, "has_value", v != "",
							)
						})
						continue
					}
					ctx = metainfo.WithPersistentValue(ctx, k, v)
				}
				return next(ctx, req, resp)
			}
		}
	}
}

// PropagateClientOption 便捷 helper:把 builder + MetaHandler + TTHeader
// 装一起,业务用 client.WithOptions(kitexmeta.PropagateClientOption(...))
// 一行挂载。
//
// ⚠️ 必须显式设 TTHeader 传输协议(2026-09-06 e2e 修复):kitex client 默认
// 传输协议不携带 TransInfo,metainfo 根本不会上线 — 原实现漏设导致透传
// 整体断链(文档宣称的"一行挂载"实际不工作)。
func PropagateClientOption(extractors ...MetaKeyExtractor) []client.Option {
	mwb := PropagateMiddlewareBuilder()
	if len(extractors) > 0 {
		mwb = WithMetaKeyExtractors(extractors...)
	}
	return []client.Option{
		client.WithMiddlewareBuilder(mwb),
		client.WithMetaHandler(transmeta.MetainfoClientHandler),
		// TTHeaderFramed（#503）：与本仓规范组合（WithBizErrorBridge /
		// chainmw 文档口径）统一——此前 TTHeader-only 与规范混用，同进程
		// 两种 thrift 传输组合放大解码层排查成本。kitex 服务端解码两侧
		// 均支持（flag sniff）；对端为非 kitex/旧版本时按 issue #503 的
		// 灰度说明回归。显式传 WithTransportProtocol 可覆盖本缺省
		// （WithBizErrorBridge 文档已声明的次序语义）。
		client.WithTransportProtocol(transport.TTHeaderFramed),
	}
}
