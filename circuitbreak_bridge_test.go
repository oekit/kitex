package kitex

import (
	"context"
	"errors"
	"testing"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/circuitbreak"
	"github.com/cloudwego/kitex/pkg/endpoint"
	"github.com/cloudwego/kitex/pkg/kerrors"
	"github.com/cloudwego/kitex/pkg/rpcinfo"
	"github.com/cloudwego/kitex/pkg/utils"

	ekiterr "github.com/oekit/pkg/errors"
)

// bridgeLoadCase 描述 bridge 下层 inner endpoint 的行为:typedBiz=true 时
// 模拟 handler 抛 BizStatusError(塞 rpcinfo 后 return nil);否则返回 linkErr。
type bridgeLoadCase struct {
	typedBiz bool
	linkErr  error
}

// runBridgeLoad 按 kitex initMiddlewares 的真实层序(CB 在 bridge 外层)堆叠
// cbs.ServiceCBMW() 与 bridge 中间件,跑 n 次返回被 ErrCircuitBreak 拒绝的
// 次数,并校验其余结果均为 bridge 产出的 *BizError。
func runBridgeLoad(t *testing.T, cbs *circuitbreak.CBSuite, n int, c bridgeLoadCase) (rejected int) {
	t.Helper()
	o := &client.Options{Configs: rpcinfo.NewRPCConfig()}
	var di utils.Slice
	WithBizErrorBridge().F(o, &di)
	if len(o.MWBs) != 1 {
		t.Fatalf("len(o.MWBs) = %d, want 1 (bridge middleware)", len(o.MWBs))
	}
	bridgeMW := o.MWBs[0](context.Background())
	inner := endpoint.Endpoint(func(ctx context.Context, _, _ interface{}) error {
		if !c.typedBiz {
			return c.linkErr
		}
		if ri := rpcinfo.GetRPCInfo(ctx); ri != nil {
			if setter, ok := ri.Invocation().(rpcinfo.InvocationSetter); ok {
				setter.SetBizStatusErr(kerrors.NewBizStatusError(40001, "insufficient balance"))
			}
		}
		return nil
	})
	h := endpoint.Chain(cbs.ServiceCBMW(), bridgeMW)(inner)
	for i := 0; i < n; i++ {
		ri := rpcinfo.NewRPCInfo(
			rpcinfo.NewEndpointInfo("caller", "Echo", nil, nil),
			rpcinfo.NewEndpointInfo("callee", "Echo", nil, nil),
			rpcinfo.NewInvocation("caller", "Echo"),
			rpcinfo.NewRPCConfig(),
			rpcinfo.NewRPCStats(),
		)
		ctx := rpcinfo.NewCtxWithRPCInfo(context.Background(), ri)
		err := h(ctx, nil, nil)
		if errors.Is(err, kerrors.ErrCircuitBreak) {
			rejected++
			continue
		}
		if _, ok := ekiterr.AsBizError(err); !ok {
			t.Fatalf("call %d: err = %v (%T), want *BizError or ErrCircuitBreak", i, err, err)
		}
	}
	return rejected
}

// TestCircuitBreaker_BizErrorBridgeDefaultTrips 复现 #522 前提:默认
// NewCBSuite 的 ErrorTypeOnServiceLevel 把 bridge 产出的 *BizError 记成
// TypeFailure,1000 次业务失败在 MinSample=200 后把整个下游熔断为
// ErrCircuitBreak。
func TestCircuitBreaker_BizErrorBridgeDefaultTrips(t *testing.T) {
	rejected := runBridgeLoad(t, circuitbreak.NewCBSuite(circuitbreak.RPCInfo2Key), 1000, bridgeLoadCase{typedBiz: true})
	if rejected == 0 {
		t.Fatal("default CBSuite must count bridged *BizError as failures and trip (#522 premise)")
	}
}

// TestCircuitBreaker_BizErrorBridgeAwareDoesNotTrip 回归(#522):换用
// NewBizErrorAwareCBSuite 后,同一业务错误密集负载 1000 次全部放行,不产生
// ErrCircuitBreak。
func TestCircuitBreaker_BizErrorBridgeAwareDoesNotTrip(t *testing.T) {
	rejected := runBridgeLoad(t, NewBizErrorAwareCBSuite(circuitbreak.RPCInfo2Key), 1000, bridgeLoadCase{typedBiz: true})
	if rejected != 0 {
		t.Fatalf("biz-error-aware CBSuite rejected %d/1000 biz failures with ErrCircuitBreak, want 0", rejected)
	}
}

// TestCircuitBreaker_BizErrorBridgeAwareStillTripsLinkFailure 回归(#522):
// 分类只忽略类型化业务错误——bridge 同样改写成 *BizError 的链路错误(timeout)
// 必须继续计入熔断失败率,不能一刀切忽略 *BizError。
func TestCircuitBreaker_BizErrorBridgeAwareStillTripsLinkFailure(t *testing.T) {
	rejected := runBridgeLoad(t, NewBizErrorAwareCBSuite(circuitbreak.RPCInfo2Key), 1000, bridgeLoadCase{linkErr: kerrors.ErrRPCTimeout})
	if rejected == 0 {
		t.Fatal("link failures (timeout) must still trip the service CB with NewBizErrorAwareCBSuite")
	}
}

// TestBizErrorAwareErrorType_Classification 分类口径:类型化业务错误 →
// TypeIgnorable;链路错误(含桥接后的 *BizError)与默认谓词同分类。
func TestBizErrorAwareErrorType_Classification(t *testing.T) {
	ctx := context.Background()
	bizFromBridge, ok := FromKitexError(kerrors.NewBizStatusError(40001, "余额不足"))
	if !ok {
		t.Fatal("FromKitexError(BizStatusError) must hold")
	}
	grpcFromBridge, ok := FromKitexError(kerrors.NewGRPCBizStatusError(40404, "not found"))
	if !ok {
		t.Fatal("FromKitexError(GRPCBizStatusError) must hold")
	}

	ignorable := []struct {
		name string
		err  error
	}{
		{"typed biz via bridge", bizFromBridge},
		{"typed biz raw kitex", kerrors.NewBizStatusError(40001, "余额不足")},
		{"grpc biz via bridge", grpcFromBridge},
		{"grpc biz raw kitex", kerrors.NewGRPCBizStatusError(40404, "not found")},
	}
	for _, tc := range ignorable {
		if got := BizErrorAwareErrorType(ctx, nil, nil, tc.err); got != circuitbreak.TypeIgnorable {
			t.Errorf("%s: ErrorType = %v, want TypeIgnorable", tc.name, got)
		}
	}

	if got := BizErrorAwareErrorType(ctx, nil, nil, nil); got != circuitbreak.TypeSuccess {
		t.Errorf("nil err: ErrorType = %v, want TypeSuccess", got)
	}

	timeoutFromBridge, ok := FromKitexError(kerrors.ErrRPCTimeout)
	if !ok {
		t.Fatal("FromKitexError(ErrRPCTimeout) must hold")
	}
	if got := BizErrorAwareErrorType(ctx, nil, nil, timeoutFromBridge); got != circuitbreak.TypeTimeout {
		t.Errorf("bridge timeout: ErrorType = %v, want TypeTimeout (链路错误不得被忽略)", got)
	}

	linkErrs := []struct {
		name string
		err  error
	}{
		{"bridge timeout", timeoutFromBridge},
		{"raw timeout", kerrors.ErrRPCTimeout},
		{"bridge detailed error", mustBridge(t, kerrors.ErrInternalException.WithCause(errors.New("boom")))},
		{"plain error", errors.New("plain")},
	}
	for _, tc := range linkErrs {
		want := circuitbreak.ErrorTypeOnServiceLevel(ctx, nil, nil, tc.err)
		if got := BizErrorAwareErrorType(ctx, nil, nil, tc.err); got != want {
			t.Errorf("%s: ErrorType = %v, want delegated %v", tc.name, got, want)
		}
	}
}

func mustBridge(t *testing.T, err error) error {
	t.Helper()
	biz, ok := FromKitexError(err)
	if !ok {
		t.Fatalf("FromKitexError(%v) must hold", err)
	}
	return biz
}

// TestBizErrorCBConflict_Detection 构造期探测:默认 CBSuite 与「wrapped 包一手」
// 的有效性陷阱必须被识别;helper / 自定义谓词 / panic 谓词 / nil 均不误报。
func TestBizErrorCBConflict_Detection(t *testing.T) {
	if !bizErrorCBFailureConflict(circuitbreak.NewCBSuite(circuitbreak.RPCInfo2Key)) {
		t.Fatal("default CBSuite must be flagged as biz-error-unsafe")
	}
	if bizErrorCBFailureConflict(NewBizErrorAwareCBSuite(circuitbreak.RPCInfo2Key)) {
		t.Fatal("NewBizErrorAwareCBSuite must not be flagged")
	}
	custom := circuitbreak.NewCBSuite(circuitbreak.RPCInfo2Key,
		circuitbreak.WithServiceGetErrorType(func(ctx context.Context, request, response interface{}, err error) circuitbreak.ErrorType {
			if _, isBiz := ekiterr.AsBizError(err); isBiz {
				return circuitbreak.TypeIgnorable
			}
			return circuitbreak.ErrorTypeOnServiceLevel(ctx, request, response, err)
		}))
	if bizErrorCBFailureConflict(custom) {
		t.Fatal("custom error-type func excluding *BizError must not be flagged")
	}
	// WithWrappedServiceGetErrorType 只在原谓词返回 TypeSuccess 时才调用自定义
	// 谓词:无法排除非 nil 的 *BizError,必须仍被判冲突(godoc 的陷阱说明)。
	wrapped := circuitbreak.NewCBSuite(circuitbreak.RPCInfo2Key,
		circuitbreak.WithWrappedServiceGetErrorType(func(context.Context, interface{}, interface{}, error) circuitbreak.ErrorType {
			return circuitbreak.TypeIgnorable
		}))
	if !bizErrorCBFailureConflict(wrapped) {
		t.Fatal("WithWrappedServiceGetErrorType cannot exempt non-nil *BizError; wrapper must be flagged")
	}
	panicky := circuitbreak.NewCBSuite(circuitbreak.RPCInfo2Key,
		circuitbreak.WithServiceGetErrorType(func(context.Context, interface{}, interface{}, error) circuitbreak.ErrorType {
			panic("boom")
		}))
	if bizErrorCBFailureConflict(panicky) {
		t.Fatal("panicking predicate must be ignored, not flagged")
	}
	if bizErrorCBFailureConflict(nil) {
		t.Fatal("nil CBSuite must not conflict")
	}
}

// TestBizErrorCBConflict_OptionDetection TailOption 探测点(#315 同一机制)
// 必须覆盖 option 顺序:bridge 在前/在后、默认/helper/无 CB 组合。
func TestBizErrorCBConflict_OptionDetection(t *testing.T) {
	o := applyClientOptions(t,
		WithBizErrorBridge(),
		client.WithCircuitBreaker(circuitbreak.NewCBSuite(circuitbreak.RPCInfo2Key)),
	)
	if got := bizErrorCBConflictSources(o); len(got) == 0 {
		t.Fatal("default CBSuite conflict not detected (CB option after bridge)")
	}

	o = applyClientOptions(t,
		client.WithCircuitBreaker(circuitbreak.NewCBSuite(circuitbreak.RPCInfo2Key)),
		WithBizErrorBridge(),
	)
	if got := bizErrorCBConflictSources(o); len(got) == 0 {
		t.Fatal("default CBSuite conflict not detected (CB option before bridge)")
	}

	o = applyClientOptions(t,
		WithBizErrorBridge(),
		client.WithCircuitBreaker(NewBizErrorAwareCBSuite(circuitbreak.RPCInfo2Key)),
	)
	if got := bizErrorCBConflictSources(o); len(got) != 0 {
		t.Fatalf("biz-error-aware CBSuite must not conflict, got %v", got)
	}

	o = applyClientOptions(t, WithBizErrorBridge())
	if got := bizErrorCBConflictSources(o); len(got) != 0 {
		t.Fatalf("no CBSuite must not conflict, got %v", got)
	}
}
