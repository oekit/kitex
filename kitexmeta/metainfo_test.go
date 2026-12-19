package kitexmeta

// 通用 metainfo 读写助手（#461）的钉子：set/get 闭环、空键/空值 no-op、
// 持久 vs 瞬时优先级、与 kitex transmeta 中转 handler 的互通。

import (
	"context"
	"testing"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/kitex/pkg/remote"
	"github.com/cloudwego/kitex/pkg/rpcinfo"
	"github.com/cloudwego/kitex/pkg/transmeta"
)

// TestWithPersistentMeta_RoundTrip 验证持久桶 set/get 闭环；封装与 metainfo
// 直读同一存储（单一真相源，封装不做二次落盘）。
func TestWithPersistentMeta_RoundTrip(t *testing.T) {
	ctx := WithPersistentMeta(context.Background(), "x-user-id", "u1")

	if v, ok := PersistentMeta(ctx, "x-user-id"); !ok || v != "u1" {
		t.Errorf("PersistentMeta = (%q, %v), want (u1, true)", v, ok)
	}
	if v, ok := Meta(ctx, "x-user-id"); !ok || v != "u1" {
		t.Errorf("Meta = (%q, %v), want (u1, true)", v, ok)
	}
	if v, ok := metainfo.GetPersistentValue(ctx, "x-user-id"); !ok || v != "u1" {
		t.Errorf("metainfo.GetPersistentValue = (%q, %v), want (u1, true)", v, ok)
	}

	if v, ok := PersistentMeta(ctx, "x-absent"); ok || v != "" {
		t.Errorf("PersistentMeta(absent) = (%q, %v), want (\"\", false)", v, ok)
	}
	if v, ok := Meta(ctx, "x-absent"); ok || v != "" {
		t.Errorf("Meta(absent) = (%q, %v), want (\"\", false)", v, ok)
	}
}

// TestWithTransientMeta_RoundTrip 验证瞬时桶 set/get：Meta 可读（瞬时兜底），
// PersistentMeta 只读持久桶（瞬时值不进持久桶）。
func TestWithTransientMeta_RoundTrip(t *testing.T) {
	ctx := WithTransientMeta(context.Background(), "x-req-id", "r1")

	if v, ok := Meta(ctx, "x-req-id"); !ok || v != "r1" {
		t.Errorf("Meta = (%q, %v), want (r1, true)", v, ok)
	}
	if v, ok := metainfo.GetValue(ctx, "x-req-id"); !ok || v != "r1" {
		t.Errorf("metainfo.GetValue = (%q, %v), want (r1, true)", v, ok)
	}
	if v, ok := PersistentMeta(ctx, "x-req-id"); ok || v != "" {
		t.Errorf("PersistentMeta = (%q, %v), want (\"\", false)（瞬时值不进持久桶）", v, ok)
	}
}

// TestMeta_PersistentWinsOverTransient 验证 Meta 优先级（#461 验收）：
// 持久桶优先、瞬时桶兜底；两桶同键不同值时取持久桶，写入序不影响结论。
func TestMeta_PersistentWinsOverTransient(t *testing.T) {
	// 先瞬时后持久
	ctx := context.Background()
	ctx = WithTransientMeta(ctx, "x-actor", "transient-val")
	ctx = WithPersistentMeta(ctx, "x-actor", "persistent-val")
	if v, ok := Meta(ctx, "x-actor"); !ok || v != "persistent-val" {
		t.Errorf("Meta = (%q, %v), want (persistent-val, true)", v, ok)
	}

	// 先持久后瞬时
	ctx = context.Background()
	ctx = WithPersistentMeta(ctx, "x-actor", "persistent-val")
	ctx = WithTransientMeta(ctx, "x-actor", "transient-val")
	if v, ok := Meta(ctx, "x-actor"); !ok || v != "persistent-val" {
		t.Errorf("Meta（反序写入）= (%q, %v), want (persistent-val, true)", v, ok)
	}
}

// TestWithMeta_EmptyKeyOrValueNoop 验证空键/空值 no-op（#461 验收）：
// 原 ctx 原样返回、不建 metainfo 桶；空写入不清同键既有值。
func TestWithMeta_EmptyKeyOrValueNoop(t *testing.T) {
	base := context.Background()

	emptyWrites := map[string]context.Context{
		"persistent-empty-key":   WithPersistentMeta(base, "", "v"),
		"persistent-empty-value": WithPersistentMeta(base, "x-k", ""),
		"transient-empty-key":    WithTransientMeta(base, "", "v"),
		"transient-empty-value":  WithTransientMeta(base, "x-k", ""),
	}
	for name, ctx := range emptyWrites {
		if metainfo.HasMetaInfo(ctx) {
			t.Errorf("%s: 空键/空值写入必须 no-op（不得建 metainfo 桶）", name)
		}
	}

	// 空写入不清除既有值（no-op ≠ 删除）
	ctx := WithPersistentMeta(base, "x-user-id", "u1")
	ctx = WithPersistentMeta(ctx, "x-user-id", "")
	if v, ok := PersistentMeta(ctx, "x-user-id"); !ok || v != "u1" {
		t.Errorf("空持久写入后 PersistentMeta = (%q, %v), want (u1, true)（不得清既有值）", v, ok)
	}
	ctx = WithTransientMeta(base, "x-req-id", "r1")
	ctx = WithTransientMeta(ctx, "x-req-id", "")
	if v, ok := Meta(ctx, "x-req-id"); !ok || v != "r1" {
		t.Errorf("空瞬时写入后 Meta = (%q, %v), want (r1, true)（不得清既有值）", v, ok)
	}
}

// TestMeta_TransmetaHandlerRoundTrip 验证与 kitex transmeta 中转 handler 的
// 互通（#461 验收）：出站 ctx 只经本包注入，过真实
// MetainfoClientHandler.WriteMeta 落 TransInfo（线上编码面），对端经真实
// MetainfoServerHandler.ReadMeta 还原进服务端 ctx——两端都能按预期读回，
// 下游去 bytedance/gopkg 直连后口径不变。
func TestMeta_TransmetaHandlerRoundTrip(t *testing.T) {
	// 客户端出站 ctx（业务只经 kitexmeta 注入）
	clientCtx := context.Background()
	clientCtx = WithPersistentMeta(clientCtx, "x-user-id", "u1")
	clientCtx = WithTransientMeta(clientCtx, "x-req-id", "r1")

	ri := rpcinfo.NewRPCInfo(nil, nil, rpcinfo.NewInvocation("", ""), rpcinfo.NewRPCConfig(), rpcinfo.NewRPCStats())
	sendMsg := remote.NewMessage(nil, ri, remote.Call, remote.Client)
	if _, err := transmeta.MetainfoClientHandler.WriteMeta(clientCtx, sendMsg); err != nil {
		t.Fatalf("WriteMeta: %v", err)
	}
	kvs := sendMsg.TransInfo().TransStrInfo()
	if kvs[metainfo.PrefixPersistent+"x-user-id"] != "u1" {
		t.Fatalf("线上 TransInfo 缺持久值（%s）: %v", metainfo.PrefixPersistent+"x-user-id", kvs)
	}
	if kvs[metainfo.PrefixTransient+"x-req-id"] != "r1" {
		t.Fatalf("线上 TransInfo 缺瞬时值（%s）: %v", metainfo.PrefixTransient+"x-req-id", kvs)
	}

	// 服务端入站：真实 ReadMeta 把 TransInfo 注入服务端 ctx
	recvMsg := remote.NewMessage(nil, ri, remote.Call, remote.Client)
	recvMsg.TransInfo().PutTransStrInfo(kvs)
	serverCtx, err := transmeta.MetainfoServerHandler.ReadMeta(context.Background(), recvMsg)
	if err != nil {
		t.Fatalf("ReadMeta: %v", err)
	}

	if v, ok := PersistentMeta(serverCtx, "x-user-id"); !ok || v != "u1" {
		t.Errorf("server PersistentMeta(x-user-id) = (%q, %v), want (u1, true)", v, ok)
	}
	if v, ok := Meta(serverCtx, "x-user-id"); !ok || v != "u1" {
		t.Errorf("server Meta(x-user-id) = (%q, %v), want (u1, true)", v, ok)
	}
	if v, ok := Meta(serverCtx, "x-req-id"); !ok || v != "r1" {
		t.Errorf("server Meta(x-req-id) = (%q, %v), want (r1, true)", v, ok)
	}
	if v, ok := PersistentMeta(serverCtx, "x-req-id"); ok || v != "" {
		t.Errorf("server PersistentMeta(x-req-id) = (%q, %v), want miss（瞬时值不落持久桶）", v, ok)
	}
}
