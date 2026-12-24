package nacosgov

import (
	"context"
	"errors"
	"testing"

	"github.com/cloudwego/kitex/pkg/fallback"
	"github.com/cloudwego/kitex/pkg/rpcinfo"
	"github.com/cloudwego/kitex/pkg/utils"
	"github.com/nacos-group/nacos-sdk-go/v2/vo"
)

type fakeArgs struct{}

func (fakeArgs) GetFirstArgument() interface{} { return "req" }

type fakeResult struct{ res interface{} }

func (r *fakeResult) GetResult() interface{}   { return r.res }
func (r *fakeResult) SetSuccess(v interface{}) { r.res = v }

func rpcCtxWithMethod(method string) (context.Context, rpcinfo.RPCInfo) {
	ri := rpcinfo.NewRPCInfo(
		rpcinfo.EmptyEndpointInfo(),
		rpcinfo.NewEndpointInfo("svc", method, nil, nil),
		rpcinfo.NewInvocation("svc", method),
		rpcinfo.NewRPCConfig(),
		nil,
	)
	return rpcinfo.NewCtxWithRPCInfo(context.Background(), ri), ri
}

func TestFallbackController_EnabledLookup(t *testing.T) {
	ctrl := &fallbackController{}
	if ctrl.enabled("echo") {
		t.Fatal("空快照默认不降级")
	}
	applier := newFallbackPolicyApplier(ctrl)
	applier.applyConfig("{\"*\":{\"enable\":true},\"echo\":{\"enable\":false}}")
	if !ctrl.enabled("other") {
		t.Fatal("通配开启应覆盖未精确配置的方法")
	}
	if ctrl.enabled("echo") {
		t.Fatal("精确方法 enable=false 应遮蔽通配开启")
	}
}

func TestFallbackApplier_FullSyncSemantics(t *testing.T) {
	ctrl := &fallbackController{}
	a := newFallbackPolicyApplier(ctrl)
	a.applyConfig("{\"m1\":{\"enable\":true},\"m2\":null}")
	if !ctrl.enabled("m1") {
		t.Fatal("m1 应启用降级")
	}
	if ctrl.enabled("m2") {
		t.Fatal("null 值应按删除处理（不降级）")
	}
	// 解析失败保持上一轮状态
	if n := a.applyConfig("not-json{"); n != -1 {
		t.Fatalf("坏 JSON 应返回 -1，得到 %d", n)
	}
	if !ctrl.enabled("m1") {
		t.Fatal("坏 JSON 不得清空上一轮快照")
	}
	// 全量替换：m1 被移除 → 回默认不降级
	a.applyConfig("{\"m3\":{\"enable\":true}}")
	if ctrl.enabled("m1") {
		t.Fatal("被移除的方法应回默认（不降级）")
	}
	if !ctrl.enabled("m3") {
		t.Fatal("m3 应启用降级")
	}
	// 空内容（Nacos 删除配置）= 整表删除 → 全部回默认
	a.applyConfig("")
	if ctrl.enabled("m3") || ctrl.enabled("*") {
		t.Fatal("空配置应全部回默认不降级")
	}
}

func TestFallbackPolicy_DynamicSwitch(t *testing.T) {
	ctrl := &fallbackController{}
	applier := newFallbackPolicyApplier(ctrl)

	calls := 0
	fn := func(_ context.Context, _ utils.KitexArgs, result utils.KitexResult, _ error) error {
		calls++
		s := "degraded"
		result.SetSuccess(&s)
		return nil
	}
	policy := newFallbackPolicy(ctrl, fn, false)

	origErr := errors.New("rpc boom")
	ctx, ri := rpcCtxWithMethod("echo")

	// 未配置（默认）→ 原错误透传，不调用业务降级函数
	fbErr, _ := policy.DoIfNeeded(ctx, ri, fakeArgs{}, &fakeResult{}, origErr)
	if !errors.Is(fbErr, origErr) || calls != 0 {
		t.Fatalf("默认不降级：err=%v calls=%d", fbErr, calls)
	}

	// Nacos 配置开启该方法 → 走降级函数并回填结果
	applier.applyConfig("{\"*\":{\"enable\":true}}")
	fbErr, _ = policy.DoIfNeeded(ctx, ri, fakeArgs{}, &fakeResult{}, origErr)
	if fbErr != nil || calls != 1 {
		t.Fatalf("启用后应降级成功：err=%v calls=%d", fbErr, calls)
	}

	// 热更关闭该精确方法（遮蔽通配）→ 回到透传
	applier.applyConfig("{\"*\":{\"enable\":true},\"echo\":{\"enable\":false}}")
	fbErr, _ = policy.DoIfNeeded(ctx, ri, fakeArgs{}, &fakeResult{}, origErr)
	if !errors.Is(fbErr, origErr) || calls != 1 {
		t.Fatalf("精确关闭后应透传原错误：err=%v calls=%d", fbErr, calls)
	}

	// nil fn 不产生降级响应（配置启用也透传）
	policyNil := newFallbackPolicy(ctrl, nil, false)
	applier.applyConfig("{\"*\":{\"enable\":true}}")
	fbErr, _ = policyNil.DoIfNeeded(ctx, ri, fakeArgs{}, &fakeResult{}, origErr)
	if !errors.Is(fbErr, origErr) {
		t.Fatalf("nil fn 应透传原错误，得到 %v", fbErr)
	}
}

func TestFallbackPolicy_ReportAsFallback(t *testing.T) {
	ctrl := &fallbackController{}
	applier := newFallbackPolicyApplier(ctrl)
	applier.applyConfig("{\"*\":{\"enable\":true}}")
	fn := func(_ context.Context, _ utils.KitexArgs, result utils.KitexResult, _ error) error {
		s := "degraded"
		result.SetSuccess(&s)
		return nil
	}
	ctx, ri := rpcCtxWithMethod("echo")
	policy := newFallbackPolicy(ctrl, fn, true)
	_, report := policy.DoIfNeeded(ctx, ri, fakeArgs{}, &fakeResult{}, errors.New("boom"))
	if !report {
		t.Fatal("ReportAsFallback 开启时降级成功应上报")
	}
	_ = fallback.IsPolicyValid(policy)
}

func TestClientSuiteFallback_WiresOption(t *testing.T) {
	stub := &stubConfigClient{
		getConfigFunc:    func(_ vo.ConfigParam) (string, error) { return "", nil },
		listenConfigFunc: func(_ vo.ConfigParam) error { return nil },
	}
	g, _ := NewGovernanceConfig(stub)
	suite := NewClientSuite("c", "s", g, WithFallback(func(context.Context, utils.KitexArgs, utils.KitexResult, error) error { return nil }))
	if len(suite.Options()) == 0 {
		t.Fatal("启用 WithFallback 后 Suite 应注入 client.WithFallback 选项")
	}
	// nil fn 不启用，不注入选项
	empty := NewClientSuite("c", "s", g, WithFallback(nil))
	if len(empty.Options()) != 0 {
		t.Fatalf("WithFallback(nil) 不应启用，得到 %d 个选项", len(empty.Options()))
	}
}
