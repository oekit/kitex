package nacosgov

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/fallback"
	klimiter "github.com/cloudwego/kitex/pkg/limiter"
	"github.com/cloudwego/kitex/server"
	"github.com/oekit/metrics/resilience"
	"github.com/oekit/pkg/contextx"
	prom "github.com/prometheus/client_golang/prometheus"
)

// ClientSuite 聚合 Kitex 客户端治理选项（retry + rpc_timeout + circuit_breaker + degradation）。
//
// 实现 [client.Suite] 接口，可通过 [client.WithSuite] 一行接入。
type ClientSuite struct {
	opts    []client.Option
	closers []func() error

	closeOnce sync.Once
	closeErr  error

	// serverSvc 是构造时的下游服务名，仅作关停资源日志标签（见
	// closerResourceName）。
	serverSvc string
	// lifecycleWired 是 [RunWithGovernance] 的接线幂等闸（CAS）：AddResource
	// 无去重，重复 Run 不双注册的责任在本包。
	lifecycleWired atomic.Bool
}

var _ client.Suite = (*ClientSuite)(nil)

// Options 返回聚合的 client.Option 列表的快照（副本，#535）：消费方对返回值
// 的就地改写（opts[0] = ...）不会改写 Suite 内部配置；切片元素为函数值，
// 快照语义为切片头拷贝（元素本身不可变）。
func (s *ClientSuite) Options() []client.Option {
	return slices.Clone(s.opts)
}

// Close 释放本 Suite 创建、且不受 kitex client 生命周期管理的治理资源
// （retry 容器内部的熔断面板；CBSuite 由 client.Close() 自动关闭，无需在此处理）。
//
// 签名遵循矩阵统一生命周期契约 Close(ctx context.Context) error：ctx 先做
// 取消预检（已取消则不下探资源释放，与 [GovernanceConfig.Close] 同一惯例）；
// 内部 closer 链（retry.Container.Close / cbStatePoller.Stop）均为同步内存面
// 收尾、无异步等待点，故 ctx 不再向下传递。
//
// 必须在所有由本 Suite 构建的 client 关闭之后再调用——提前调用会使 retry
// 容器的重试熔断面板失效。幂等，可安全重复调用。
func (s *ClientSuite) Close(ctx context.Context) error {
	ctx = contextx.OrBackground(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}

	s.closeOnce.Do(func() {
		for _, c := range s.closers {
			if err := c(); err != nil && s.closeErr == nil {
				s.closeErr = err
			}
		}
	})
	return s.closeErr
}

// ServerSuite 聚合 Kitex 服务端治理选项（limiter）。
//
// 实现 [server.Suite] 接口，可通过 [server.WithSuite] 一行接入。
type ServerSuite struct {
	opts []server.Option
}

var _ server.Suite = (*ServerSuite)(nil)

// Options 返回聚合的 server.Option 列表的快照（副本，#535）：消费方对返回值
// 的就地改写（opts[0] = ...）不会改写 Suite 内部配置。
func (s *ServerSuite) Options() []server.Option {
	return slices.Clone(s.opts)
}

// ClientSuiteOption 是 [NewClientSuite] 的配置选项函数类型。
type ClientSuiteOption func(*clientSuiteConfig)

type clientSuiteConfig struct {
	retryEnabled        bool
	rpcTimeoutEnabled   bool
	circuitBreakEnabled bool
	fallbackFn          fallback.Func
	fallbackReportAsFB  bool
	metricsReg          prom.Registerer
	metricsNS           string
}

// WithRetry 启用 retry 策略热更新。
func WithRetry() ClientSuiteOption {
	return func(c *clientSuiteConfig) { c.retryEnabled = true }
}

// WithRPCTimeout 启用 rpc_timeout 策略热更新。
func WithRPCTimeout() ClientSuiteOption {
	return func(c *clientSuiteConfig) { c.rpcTimeoutEnabled = true }
}

// WithCircuitBreaker 启用 circuit_breaker 策略热更新。
func WithCircuitBreaker() ClientSuiteOption {
	return func(c *clientSuiteConfig) { c.circuitBreakEnabled = true }
}

// WithFallback 启用 degradation 类别热更新并注入业务降级函数（#495）。
//
// fn 为 kitex fallback.Func 口径的降级响应生成器；Nacos
// {clientService}.{serverService}.degradation 配置按方法开关决定是否调用 fn
// （见 [FallbackConfig]）。fn 为 nil 时不启用本类别；启用后 gov 为 nil 与
// 其他策略同口径构造期 panic fail-fast。
func WithFallback(fn fallback.Func) ClientSuiteOption {
	return func(c *clientSuiteConfig) {
		if fn != nil {
			c.fallbackFn = fn
		}
	}
}

// WithFallbackReportAsFallback 让降级成功时把指标上报为降级结果
// （kitex Policy.EnableReportAsFallback，构造期固定开关）。
func WithFallbackReportAsFallback() ClientSuiteOption {
	return func(c *clientSuiteConfig) { c.fallbackReportAsFB = true }
}

// WithMetrics 启用弹性指标（熔断状态/迁移/拒绝/重试，kind="kitex"），
// 形态对齐 httpx.WithMetrics 与 nns endpoint.WithMetrics。
// reg 为 nil 时无指标；namespace 为空时用 "kitex"。
// 重试计数经 metainfo 的 retry.TransitKey（kitex retry 容器每次重试
// 重新走 middleware 链并注入序号）；方法级 RPC 视角（吞吐/时延按
// caller/callee/method/status/retry 分维）另见 kitexprom 桥接包。
func WithMetrics(reg prom.Registerer, namespace string) ClientSuiteOption {
	return func(c *clientSuiteConfig) {
		c.metricsReg = reg
		c.metricsNS = namespace
	}
}

// NewClientSuite 创建客户端治理 Suite。
//
// clientService 为当前服务名，serverService 为被调服务名。
// governance 为 [NewGovernanceConfig] 返回的治理配置客户端。
//
// gov 为 nil 且显式启用了任一策略（[WithRetry]/[WithRPCTimeout]/
// [WithCircuitBreaker]）时构造期 panic fail-fast（#315）：旧实现只打 Warn
// 并静默不装策略，Nacos 配置客户端漏传/构造失败时治理层全裸奔且无信号。
// 不需要治理策略时不要传上述 option。
//
// 订阅失败（Nacos 抖动）不会 panic：经 gov.SubscriptionStates() 可查当前
// 降级状态，后台按指数退避自动重连。
//
// 使用方式：
//
//	suite := nacosgov.NewClientSuite("my-service", "echo-service", gov,
//	    nacosgov.WithRetry(),
//	    nacosgov.WithRPCTimeout(),
//	)
//	cli, _ := echo.NewClient("echo-service", client.WithSuite(suite))
func NewClientSuite(clientService, serverService string, gov *GovernanceConfig, opts ...ClientSuiteOption) *ClientSuite {
	cfg := &clientSuiteConfig{}
	for _, opt := range opts {
		opt(cfg)
	}

	var clientOpts []client.Option
	var closers []func() error

	if gov == nil && (cfg.retryEnabled || cfg.rpcTimeoutEnabled || cfg.circuitBreakEnabled || cfg.fallbackFn != nil) {
		panic("kitex: NewClientSuite: governance config 不能为 nil（显式启用了 retry/rpc_timeout/circuit_breaker/degradation；构造期 fail-fast，#315）")
	}
	if cfg.retryEnabled && gov != nil {
		opts, closer := withRetry(clientService, serverService, gov)
		clientOpts = append(clientOpts, opts...)
		closers = append(closers, closer)
	}
	if cfg.rpcTimeoutEnabled && gov != nil {
		clientOpts = append(clientOpts, withRPCTimeout(clientService, serverService, gov)...)
	}
	if cfg.circuitBreakEnabled && gov != nil {
		var m *resilience.Metrics
		if cfg.metricsReg != nil {
			ns := cfg.metricsNS
			if ns == "" {
				ns = "kitex"
			}
			m = resilience.NewMetrics(cfg.metricsReg, ns)
		}
		cbOpts, cbCloser := withCircuitBreaker(clientService, serverService, gov, m)
		clientOpts = append(clientOpts, cbOpts...)
		if cbCloser != nil {
			closers = append(closers, cbCloser)
		}
	}

	if cfg.fallbackFn != nil && gov != nil {
		clientOpts = append(clientOpts, withFallback(clientService, serverService, gov, cfg.fallbackFn, cfg.fallbackReportAsFB)...)
	}

	return &ClientSuite{opts: clientOpts, closers: closers, serverSvc: serverService}
}

// ServerSuiteOption 是 [NewServerSuite] 的配置选项函数类型。
type ServerSuiteOption func(*serverSuiteConfig)

type serverSuiteConfig struct {
	limiterEnabled bool
	limitReporter  klimiter.LimitReporter
}

// WithLimiter 启用 limiter 策略热更新。
func WithLimiter() ServerSuiteOption {
	return func(c *serverSuiteConfig) { c.limiterEnabled = true }
}

// WithLimitReporter 注入限流过载上报器（kitex 在连接/QPS 超限拒绝请求时回调）。
// 未注入时默认使用内置的节流日志上报（每类事件至多每秒一条 Warn）。
func WithLimitReporter(r klimiter.LimitReporter) ServerSuiteOption {
	return func(c *serverSuiteConfig) { c.limitReporter = r }
}

// NewServerSuite 创建服务端治理 Suite。
//
// serverService 为当前服务名。
// governance 为 [NewGovernanceConfig] 返回的治理配置客户端。
//
// gov 为 nil 且显式启用 [WithLimiter] 时构造期 panic fail-fast（#315）：
// 旧实现只打 Warn 并静默不装限流，Nacos 配置客户端漏传/构造失败时治理层
// 全裸奔且无信号。不需要限流时不要传 WithLimiter。
//
// 订阅失败（Nacos 抖动）不会 panic：经 gov.SubscriptionStates() 可查当前
// 降级状态，后台按指数退避自动重连。
//
// 使用方式：
//
//	suite := nacosgov.NewServerSuite("echo-service", gov, nacosgov.WithLimiter())
//	svr := echo.NewServer(new(Impl), server.WithSuite(suite))
func NewServerSuite(serverService string, gov *GovernanceConfig, opts ...ServerSuiteOption) *ServerSuite {
	cfg := &serverSuiteConfig{}
	for _, opt := range opts {
		opt(cfg)
	}

	var serverOpts []server.Option

	if gov == nil && cfg.limiterEnabled {
		panic("kitex: NewServerSuite: governance config 不能为 nil（显式启用了 limiter；构造期 fail-fast，#315）")
	}
	if cfg.limiterEnabled && gov != nil {
		serverOpts = append(serverOpts, withLimiter(serverService, gov, cfg.limitReporter)...)
	}

	return &ServerSuite{opts: serverOpts}
}
