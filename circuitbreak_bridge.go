package kitex

import (
	"context"
	"strings"
	"sync"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/circuitbreak"
	"github.com/cloudwego/kitex/pkg/kerrors"

	ekiterr "github.com/oekit/pkg/errors"
)

// BizErrorAwareErrorType 是服务级熔断的错误分类谓词,与 [WithBizErrorBridge]
// 配套(#522):把「类型化业务错误」(错误链含 kerrors.BizStatusErrorIface,含
// bridge 改写出的 *ekiterr.BizError)记为 circuitbreak.TypeIgnorable——业务失败
// 不计入熔断失败率、不触发 ErrCircuitBreak;其余错误原样委托
// circuitbreak.ErrorTypeOnServiceLevel 分类。
//
// 不能按 ekiterr.AsBizError(err) 一刀切忽略:*BizError 同时承载业务错误与链路
// 错误(bridge 把 timeout / 无实例 / ACL / overlimit / DetailedError 也改写成
// *BizError),全忽略会让服务级熔断对真实链路故障完全失效。
//
// 用法(自行构造 CBSuite 时):
//
//	cbs := circuitbreak.NewCBSuite(circuitbreak.RPCInfo2Key,
//	    circuitbreak.WithServiceGetErrorType(kitex.BizErrorAwareErrorType))
//
// ⚠️ 用 circuitbreak.WithWrappedServiceGetErrorType 包自定义谓词无效:
// circuitbreak.WrapErrorTypeFunc 只在原谓词返回 TypeSuccess 时才调用自定义谓词,
// 而 ErrorTypeOnServiceLevel 对非 nil 的 *BizError 已返回 TypeFailure。
func BizErrorAwareErrorType(ctx context.Context, request, response interface{}, err error) circuitbreak.ErrorType {
	if err != nil {
		if _, ok := kerrors.FromBizStatusError(err); ok {
			return circuitbreak.TypeIgnorable
		}
	}
	return circuitbreak.ErrorTypeOnServiceLevel(ctx, request, response, err)
}

// NewBizErrorAwareCBSuite 构造与 [WithBizErrorBridge] 兼容的服务级熔断套件
// (#522):等价于 circuitbreak.NewCBSuite(genKey, circuitbreak.WithServiceGetErrorType(
// [BizErrorAwareErrorType]), opts...)。genKey 与 kitex 原生 NewCBSuite 同义
// (如 circuitbreak.RPCInfo2Key)。
//
// opts 追加在业务错误友好分类之后:若自行再传 circuitbreak.WithServiceGetErrorType /
// WithWrappedServiceGetErrorType 会覆盖默认分类,需自行保证类型化业务错误
// 不计入熔断失败率。
func NewBizErrorAwareCBSuite(genKey circuitbreak.GenServiceCBKeyFunc, opts ...circuitbreak.CBSuiteOption) *circuitbreak.CBSuite {
	all := make([]circuitbreak.CBSuiteOption, 0, len(opts)+1)
	all = append(all, circuitbreak.WithServiceGetErrorType(BizErrorAwareErrorType))
	all = append(all, opts...)
	return circuitbreak.NewCBSuite(genKey, all...)
}

// bizErrorCBWarnOnce 保证熔断冲突告警进程内只告警一次(同 #315 机制)。
var bizErrorCBWarnOnce sync.Once

// bizErrorCBProbeErr 构造合成 *BizError 探测 CBSuite 错误分类谓词:cause 带
// kitex BizStatusError,既覆盖按 ekiterr.AsBizError 判定的谓词,也覆盖按
// kerrors.FromBizStatusError 判定的谓词。
func bizErrorCBProbeErr() error {
	return ekiterr.WrapBizError(40001, "biz-error-bridge probe",
		kerrors.NewBizStatusError(40001, "biz-error-bridge probe"))
}

// bizErrorCBFailureConflict 探测 cbs 的服务级错误分类谓词:返回 true 表示桥接后
// 的类型化业务错误仍会被记为熔断失败(TypeFailure/TypeTimeout)。语义探测(与
// #315 retriesBizError 同口径),不比对函数指针;谓词 panic 按不冲突吞掉——
// 诊断探测不能把 client 构造打挂。
func bizErrorCBFailureConflict(cbs *circuitbreak.CBSuite) (conflict bool) {
	if cbs == nil {
		return false
	}
	defer func() {
		if recover() != nil {
			conflict = false
		}
	}()
	ctl := cbs.ServiceControl()
	if ctl == nil || ctl.GetErrorType == nil {
		return false
	}
	switch ctl.GetErrorType(context.Background(), nil, nil, bizErrorCBProbeErr()) {
	case circuitbreak.TypeFailure, circuitbreak.TypeTimeout:
		return true
	}
	return false
}

// bizErrorCBConflictSources 返回与 [WithBizErrorBridge] 冲突的熔断配置来源:
// o.CBSuite 的服务级错误分类谓词会把桥接后的类型化业务错误计入失败率。
func bizErrorCBConflictSources(o *client.Options) []string {
	if o == nil || o.CBSuite == nil {
		return nil
	}
	if bizErrorCBFailureConflict(o.CBSuite) {
		return []string{"client.WithCircuitBreaker(...) service-level error type counts *BizError as failure"}
	}
	return nil
}

// warnBizErrorCBConflict 在构造期检测「BizError 桥 + 会统计业务错误的
// CBSuite」并告警一次(#522):默认 NewCBSuite 的 ErrorTypeOnServiceLevel 把
// 非 nil 的 *BizError 一律记 TypeFailure,业务错误密集的合法负载会把下游打成
// ErrCircuitBreak 全量拒流。无法替你替换已传入的 CBSuite,故只做显式信号;
// godoc 已给出 NewBizErrorAwareCBSuite / BizErrorAwareErrorType 的配套写法。
func warnBizErrorCBConflict(o *client.Options) {
	sources := bizErrorCBConflictSources(o)
	if len(sources) == 0 {
		return
	}
	bizErrorCBWarnOnce.Do(func() {
		bizBridgeLog.Warn("WithBizErrorBridge marks typed business failures as non-nil *BizError, which kitex's default service-level circuit breaker counts as failures and can trip into ErrCircuitBreak on business-error-heavy traffic; build the client CBSuite with kitex.NewBizErrorAwareCBSuite(genKey) or circuitbreak.WithServiceGetErrorType(kitex.BizErrorAwareErrorType)",
			"sources", strings.Join(sources, ", "))
	})
}
