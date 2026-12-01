package nacosgov

import (
	"github.com/oekit/core/lifecycle"
	ekiterr "github.com/oekit/pkg/errors"
)

// 生命周期接线资源名（AddResource 的日志标签，宿主关停日志按名标识资源）。
const (
	// govResourceName 是 [GovernanceConfig.Close]（断订阅根）的关停资源名。
	govResourceName = "kitex-gov"

	// govSuiteResourcePrefix 是 [ClientSuite.Close]（本地治理运行件：retry
	// 容器的百分比熔断面板 / cb 状态轮询器）的关停资源名前缀，实际名追加
	// ":" + serverService（构造 suite 时的下游服务名），多 suite 场景日志
	// 可区分。
	govSuiteResourcePrefix = "kitex-gov-suite"
)

// RunWithGovernance 把 Nacos 治理组件的优雅关停接线进宿主生命周期：
// [GovernanceConfig.Close]（断订阅）与 [ClientSuite.Close]（收本地治理
// 运行件）经 [lifecycle.App.AddResource] 注册为关停资源，宿主优雅关停时
// 自动按位次调用——治理族此前是家族里唯一「Close 只存在于文档、关停序列
// 够不着」的组件（对照：hertz RunServer 自动 AddResource；nns.RunWithLifecycle
// 注册 Deregister closer；bootstrap/nacos 把 NNSClient.Close 落 PhaseFinal），
// 消费方不再手写 Close 对称调用。
//
// 订阅在构造期已经发生（[NewClientSuite] 内部即完成 gov.subscribe），本方法
// 只接线关停面，不发起任何 Nacos 交互。[ServerSuite] 无 Close 面（limiter
// 策略随 server 生命周期消亡），无需接线。
//
// 参数：
//   - app：宿主生命周期契约。bootstrap.App 隐式满足 [lifecycle.App]（零适配）；
//     裸 [lifecycle.Manager] 宿主的位次语义不同，见「位次推导」节。
//   - gov：治理配置根（订阅通道）。nil 返回 error（fail-fast，与
//     [NewGovernanceConfig] 对 nil client 的口径一致）。
//   - suites：需要关停的 ClientSuite，可变长——多下游各建一个 suite 共享
//     同一 gov 是常规形态；不传 = 仅接线 gov（纯 server / limiter 场景）。
//     元素 nil 返回 error（先全校验后接线，不会留下半接线状态）。
//
// # 幂等（重复 Run 不双注册）
//
// bootstrap 的 AddResource 与 lifecycle.Manager 的 Add 都是 append-only、
// 无去重，幂等责任在本包：gov 与每个 suite 各持一把 CAS 闸，重复调用对
// 已接线组件是 no-op（返回 nil）；并发调用安全。闸是组件级一次性的：
// 同一组件跨宿主重复接线以首次为准，不支持「Close 后复用并接入新宿主」的
// 再接线（该场景请新建 GovernanceConfig）。
//
// # 位次推导（注册序 → 执行序，按宿主分叉）
//
// 本方法的**注册序**固定为：先 gov、后各 suite。**执行序**由宿主的资源窗
// 语义决定，两条主路径：
//
//  1. bootstrap.App（canonical 宿主，本文档与测试均按它钉）：AddResource
//     落 lifecycle.PhaseClose **逆序窗**（bootstrap/app.go 的结构保证），
//     同窗按注册逆序消费 ⇒ 执行序 = suite → gov，且先于一切晚于本调用
//     注册的资源：
//     - 构造序 gov → suite（[NewClientSuite] 持 gov 引用、其 applier 回调
//     注册进 gov 的回调表）；core/lifecycle phase.go 的资源释放惯例是
//     「后建先放」（依赖方向反向释放）⇒ suite 先收、gov 后断。
//     - gov 是 Nacos 订阅通道（配置源连接面），最后断——对齐 bootstrap/nacos
//     把 NNSClient.Close 落 PhaseFinal（「注册中心的连接面，必须最后断」）
//     与 bootstrap/obs 把 tracing exporter shutdown 落 PhaseFinal 的收尾
//     窗口径。
//     - gov ↔ suite 相对序的机械安全性已对 kitex v0.16.4 源码核实：gov 热更
//     派发的两条写路径（retry.Container.NotifyPolicyChange 为 RWMutex +
//     retryerMap 写、CBSuite.UpdateServiceCBConfig 为 sync.Map Store）与
//     对侧 Close（rc.Close → cbSuite.Close 只置 nil panel 字段）无共享
//     可变状态，两种相对序（含裸 Manager 宿主的反向序）均无危害面。
//  2. 裸 lifecycle.Manager（AddResourceTimeout → Add → PhaseDefault FIFO）：
//     执行序 = 注册序 = gov → suite，晚于本调用注册的资源更晚执行。位次
//     随注册序线性推导，无逆序窗。
//
// # 调用序契约（唯一硬位次约束）
//
// [ClientSuite.Close] 的既有契约：**必须在全部由该 suite 构建的 client
// 关闭之后再调用**（提前调用使 retry 容器的重试熔断面板失效）。该约束由
// 调用序承载：
//
// ⚠️ bootstrap.App 宿主下，本方法必须在 kitex.RunServer 与 client closer
// 注册**之前**调用——PhaseClose 逆序 ⇒ 先注册者后执行，gov/suite 才落关停
// 尾窗（server → client → suite → gov）：
//
//	b, _ := bootstrap.New(bootstrap.WithServiceName("my-svc"))
//	b.Run(func(app *bootstrap.App) error {
//	    gov, _ := nacosgov.NewGovernanceConfig(cfgCli)
//	    suite := nacosgov.NewClientSuite("my-svc", "echo", gov,
//	        nacosgov.WithRetry(), nacosgov.WithCircuitBreaker())
//	    // ① 先接线：此刻注册位次最靠前 ⇒ 关停位次最靠后（尾窗）
//	    if err := nacosgov.RunWithGovernance(app, gov, suite); err != nil {
//	        return err
//	    }
//	    // ② 再构造 server / client、注册其它资源（后注册 ⇒ 先关闭）
//	    cli := echo.NewClient("echo", client.WithSuite(suite))
//	    app.AddResource("echo-client", cli.Close) // client closer（可选）
//	    kitex.RunServer(app, "kitex-echo", svr,
//	        kitex.WithOnReady(func(ctx context.Context) { app.Ready() }))
//	    <-app.Context().Done() // 阻塞直到优雅关闭
//	    return nil
//	})
//
// 反例（勿用，对齐 nns.RunWithLifecycle 文档的反例节）：把本方法放在
// RunServer / client closer 注册**之后**调用——PhaseClose 逆序把位次反转，
// suite.Close 先于 client/server 关闭执行，排空窗口内 handler 的出站 RPC
// 拿到已收尾的 retry 熔断面板（suite 契约明示的危害）。裸 lifecycle.Manager
// 宿主（PhaseDefault FIFO，无逆序窗）下位次随注册序线性排列，本方法应放在
// 全部资源注册**之后**调用，使 gov/suite 落尾窗。
func RunWithGovernance(app lifecycle.App, gov *GovernanceConfig, suites ...*ClientSuite) error {
	if app == nil {
		return ekiterr.New("kitex governance: lifecycle app must not be nil")
	}
	if gov == nil {
		return ekiterr.New("kitex governance: governance config must not be nil")
	}
	for _, s := range suites {
		if s == nil {
			return ekiterr.New("kitex governance: client suite must not be nil")
		}
	}

	// 注册序 gov → suite（位次推导见 doc；执行序由宿主资源窗语义决定：
	// bootstrap.App PhaseClose 逆序 ⇒ suite → gov，裸 Manager FIFO ⇒ gov → suite）。
	// CAS 闸：重复 Run 对已接线组件 no-op（append-only 的 AddResource 无去重，
	// 幂等责任在本包）。
	if gov.lifecycleWired.CompareAndSwap(false, true) {
		app.AddResource(govResourceName, gov.Close)
	}
	for _, s := range suites {
		if s.lifecycleWired.CompareAndSwap(false, true) {
			app.AddResource(s.closerResourceName(), s.Close)
		}
	}
	return nil
}

// closerResourceName 返回 suite 关停资源的日志名。
func (s *ClientSuite) closerResourceName() string {
	if s.serverSvc == "" {
		return govSuiteResourcePrefix
	}
	return govSuiteResourcePrefix + ":" + s.serverSvc
}
