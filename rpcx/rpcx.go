package rpcx

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/loadbalance"
	"github.com/cloudwego/kitex/pkg/loadbalance/lbcache"
	nnskitex "github.com/oekit/kitex/nns/kitex"
	kitexprom "github.com/oekit/kitex/observability/metrics/instrumentation/kitexprom"
	kitexotel "github.com/oekit/kitex/observability/tracing/instrumentation/kitexotel"
	emetrics "github.com/oekit/metrics"
	nnsclient "github.com/oekit/nns/client"
	"github.com/oekit/registry"
)

// DefaultRPCTimeout 默认 RPC 超时。
const DefaultRPCTimeout = 60 * time.Second

// DefaultConnectTimeout 默认建连超时。
const DefaultConnectTimeout = 2 * time.Second

// Options 客户端构造选项的聚合。
type Options struct {
	NNS            *nnsclient.ServiceClient
	Fallback       string
	RPCTimeout     time.Duration
	ConnectTimeout time.Duration
	Trace          bool
	DiscoveryName  string
}

// ClientOption 客户端构造选项。
type ClientOption func(*Options)

// WithNNS 启用 NNS 服务发现（优先于静态回退；含 NNS 自身降级链）。
func WithNNS(sc *nnsclient.ServiceClient) ClientOption {
	return func(o *Options) { o.NNS = sc }
}

// WithFallbackAddr 设置静态回退地址（NNS 缺失时使用）。
func WithFallbackAddr(addr string) ClientOption {
	return func(o *Options) { o.Fallback = addr }
}

// WithRPCTimeout 覆盖 RPC 超时。d <= 0 由 [NewOptions] 判错（构造期 fail-fast）；
// 要默认值就不传本选项。
func WithRPCTimeout(d time.Duration) ClientOption {
	return func(o *Options) { o.RPCTimeout = d }
}

// WithConnectTimeout 覆盖建连超时。d <= 0 由 [NewOptions] 判错；要默认值
// [DefaultConnectTimeout] 就不传本选项。
func WithConnectTimeout(d time.Duration) ClientOption {
	return func(o *Options) { o.ConnectTimeout = d }
}

// WithDiscoveryName 设置 NNS 发现名；空值由各服务适配层回退到默认名。
func WithDiscoveryName(name string) ClientOption {
	return func(o *Options) { o.DiscoveryName = name }
}

// ResolveDiscoveryName 返回配置的发现名，空白时回退到 fallback。
func ResolveDiscoveryName(configured, fallback string) string {
	if name := strings.TrimSpace(configured); name != "" {
		return name
	}
	return fallback
}

// WithTraceMiddleware 启用 trace_id 跨 Kitex 边界透传（TTHeader 持久 metainfo）。
func WithTraceMiddleware() ClientOption {
	return func(o *Options) { o.Trace = true }
}

// NewOptions 汇总选项并校验。校验在选项全部应用**之后**执行：选项写入的非正
// 超时判错（fail-fast，不静默替换成默认值——负值多半是配置符号错误）；既无 NNS
// 又无回退地址时判错。位置参数 defaultTimeout 是缺省值而非覆盖值，非正回退
// [DefaultRPCTimeout]。
func NewOptions(defaultFallback string, defaultTimeout time.Duration, opts ...ClientOption) (*Options, error) {
	o := &Options{Fallback: defaultFallback, RPCTimeout: defaultTimeout, ConnectTimeout: DefaultConnectTimeout}
	if o.RPCTimeout <= 0 {
		o.RPCTimeout = DefaultRPCTimeout
	}
	for _, f := range opts {
		if f != nil {
			f(o)
		}
	}
	if o.RPCTimeout <= 0 {
		return nil, fmt.Errorf("rpcx: WithRPCTimeout: non-positive timeout %v", o.RPCTimeout)
	}
	if o.ConnectTimeout <= 0 {
		return nil, fmt.Errorf("rpcx: WithConnectTimeout: non-positive timeout %v", o.ConnectTimeout)
	}
	if o.NNS == nil && o.Fallback == "" {
		return nil, errors.New("rpcx: neither NNS service client nor fallback addr configured")
	}
	return o, nil
}

// rpcTimeout / connectTimeout 返回归一化后的超时：Options 字段导出、允许直接
// 构造绕过 [NewOptions]，零值在此回退默认而不是传给 kitex。
func (o *Options) rpcTimeout() time.Duration {
	if o.RPCTimeout <= 0 {
		return DefaultRPCTimeout
	}
	return o.RPCTimeout
}

func (o *Options) connectTimeout() time.Duration {
	if o.ConnectTimeout <= 0 {
		return DefaultConnectTimeout
	}
	return o.ConnectTimeout
}

// DefaultWeight 保留给读取默认权重的服务适配层（单源 [registry.DefaultInstanceWeight]，
// 解析时由 oekit 统一填充）。
const DefaultWeight = int(registry.DefaultInstanceWeight)

// ClientOptions 组装 kitex client option：超时、连接超时、OTel trace 透传、
// Prometheus metrics、可选 trace_id 中间件，以及 NNS 优先 / 静态回退的发现配置。
//
// ⚠️ [ClientTraceMiddleware] 依赖 kitexotel suite 一并启用的 TTHeader 传输与
// MetainfoClientHandler（metainfo 上线的必要条件，见 trace.go）。suite 当前恒装；
// 若未来改为可选，trace 中间件必须随之显式接线，否则透传静默断链。
func ClientOptions(o *Options) []client.Option {
	copts := []client.Option{
		client.WithRPCTimeout(o.rpcTimeout()),
		client.WithConnectTimeout(o.connectTimeout()),
		// 观测性（oekit/kitex）：OTel trace 透传（TTHeader metainfo）+ Prometheus metrics
		client.WithSuite(kitexotel.NewClientTracingSuite()),
		kitexprom.ClientOption(emetrics.Registry),
	}
	if o.Trace {
		copts = append(copts, client.WithMiddleware(ClientTraceMiddleware()))
	}
	if o.NNS != nil {
		// ServiceClient 保留静态、缓存和发现降级链。Kitex 在整数转换后补齐非正权重。
		// Kitex 按解析器名称跨客户端共享负载均衡工厂。不同 NNS 的解析器同名，
		// 因此只保留各客户端内部的缓存和刷新，避免复用其他注册中心的实例。
		copts = append(copts,
			client.WithResolver(nnskitex.NewResolver(o.NNS)),
			client.WithLoadBalancer(loadbalance.NewWeightedBalancer(), &lbcache.Options{Cacheable: false}),
		)
	} else if o.Fallback != "" {
		copts = append(copts, client.WithHostPorts(o.Fallback))
	}
	return copts
}
