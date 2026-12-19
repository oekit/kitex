package kitexmeta

// 通用 metainfo 读写助手（#461）：把 bytedance/gopkg/cloud/metainfo 的
// 持久桶 / 瞬时桶读写收口到本包，业务自定义元数据（x-api-key /
// authorization / x-user-id 等）的注入与读取不再需要下游直连
// bytedance/gopkg。薄封装——全部委托 metainfo，trace_id / 元数据仍以
// metainfo 为单一真相源（读写同桶同键，与直连口径逐字节一致）。
//
// 两条既有硬契约原样继承（见 [WithMetaKeyExtractors] 的 #425 判例，对
// 通用写入口同样成立）：
//
//  1. 键全链路大小写敏感：metainfo 桶内按键逐字节匹配，TTHeader 原样传键
//     ——服务 A 写 "X-User-Id"、服务 B 读 "x-user-id" ⇒ 静默断链（链路上
//     无任何错误）。统一小写键（x-user-id / x-api-key / authorization）。
//  2. 空键 / 空值写入是 no-op：[WithPersistentMeta] / [WithTransientMeta]
//     直接委托 metainfo.WithPersistentValue / metainfo.WithValue，上游对
//     空 key 或空 value 直接不写并返回原 ctx——不报错、不告警，也不清除
//     同键既有值。这是「用户未登录 ⇒ value 为空」类常态，调用方须在写入前
//     自行判空（需要删除语义用 metainfo.DelPersistentValue / DelValue）。

import (
	"context"

	"github.com/bytedance/gopkg/cloud/metainfo"
)

// WithPersistentMeta 把 key/value 写入 metainfo 持久桶：全链路透传，跨
// 每一跳 RPC 可见（服务端经 transmeta.MetainfoServerHandler 还原进 ctx，
// [PersistentMeta] / [Meta] 可读）。
//
// 委托 metainfo.WithPersistentValue，空 key 或空 value 是 no-op（返回原
// ctx，见包文件头契约 2）。键建议小写（契约 1）。
func WithPersistentMeta(ctx context.Context, key, value string) context.Context {
	return metainfo.WithPersistentValue(ctx, key, value)
}

// WithTransientMeta 把 key/value 写入 metainfo 瞬时桶：单跳透传，仅下一跳
// RPC 可见，不会继续向后传递（与 [WithPersistentMeta] 的全链路透传相对，
// 后者才是业务元数据跨多跳的通道）。
//
// 委托 metainfo.WithValue，空 key 或空 value 是 no-op（返回原 ctx，见包
// 文件头契约 2）。键建议小写（契约 1）。
func WithTransientMeta(ctx context.Context, key, value string) context.Context {
	return metainfo.WithValue(ctx, key, value)
}

// PersistentMeta 从 metainfo 持久桶读 key 的值（全链路透传通道）。
// 仅查持久桶；瞬时桶的值经 [Meta] 读取。键大小写敏感，建议小写。
func PersistentMeta(ctx context.Context, key string) (string, bool) {
	return metainfo.GetPersistentValue(ctx, key)
}

// Meta 读 key 的元数据值：持久桶优先、瞬时桶兜底（与服务端鉴权读取口径
// 一致——持久桶是全链路透传通道，瞬时桶是本跳或上一跳带来的单跳值）。
// 瞬时兜底经 metainfo.GetValue，覆盖 transient 与 stale（transient-upstream）
// 两个瞬时存储；两桶同键不同值时取持久桶的值。键大小写敏感，建议小写。
func Meta(ctx context.Context, key string) (string, bool) {
	if v, ok := metainfo.GetPersistentValue(ctx, key); ok {
		return v, true
	}
	return metainfo.GetValue(ctx, key)
}
