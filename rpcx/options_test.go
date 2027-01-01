package rpcx

import (
	"io"
	"testing"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/rpcinfo"
	"github.com/cloudwego/kitex/pkg/serviceinfo"
	"github.com/cloudwego/kitex/pkg/warmup"
)

func TestNewOptions_RequiresNNSOrFallback(t *testing.T) {
	if _, err := NewOptions("", 0); err == nil {
		t.Fatal("expected error when neither NNS nor fallback is configured")
	}
	o, err := NewOptions("127.0.0.1:9000", 0)
	if err != nil {
		t.Fatal(err)
	}
	if o.Fallback != "127.0.0.1:9000" {
		t.Fatalf("Fallback = %q", o.Fallback)
	}
}

// 构造期非法值 fail-fast（AGENTS「Option 非法值总则」①）：显式传非正超时判错，
// 不静默替换成默认值——负值多半是配置符号错误，替换会把它藏起来。
func TestNewOptions_NonPositiveRPCTimeoutOptionIsError(t *testing.T) {
	for _, d := range []time.Duration{0, -time.Second} {
		o, err := NewOptions("127.0.0.1:9000", time.Second, WithRPCTimeout(d))
		if err == nil {
			t.Fatalf("WithRPCTimeout(%v): expected error, got RPCTimeout=%v", d, o.RPCTimeout)
		}
		if o != nil {
			t.Fatalf("WithRPCTimeout(%v): expected nil Options on error", d)
		}
	}
}

// 位置参数 defaultTimeout 是「缺省值」而非「覆盖值」：非正 = 未提供，回退 DefaultRPCTimeout。
func TestNewOptions_NonPositiveDefaultTimeoutUsesDefault(t *testing.T) {
	for _, d := range []time.Duration{0, -time.Second} {
		o, err := NewOptions("127.0.0.1:9000", d)
		if err != nil {
			t.Fatal(err)
		}
		if o.RPCTimeout != DefaultRPCTimeout {
			t.Fatalf("defaultTimeout %v: RPCTimeout = %v, want %v", d, o.RPCTimeout, DefaultRPCTimeout)
		}
	}
}

func TestNewOptions_RPCTimeoutOptionOverridesDefault(t *testing.T) {
	o, err := NewOptions("127.0.0.1:9000", time.Second, WithRPCTimeout(3*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if o.RPCTimeout != 3*time.Second {
		t.Fatalf("RPCTimeout = %v, want 3s", o.RPCTimeout)
	}
}

func TestNewOptions_DefaultConnectTimeout(t *testing.T) {
	o, err := NewOptions("127.0.0.1:9000", 0)
	if err != nil {
		t.Fatal(err)
	}
	if o.ConnectTimeout != DefaultConnectTimeout {
		t.Fatalf("ConnectTimeout = %v, want %v", o.ConnectTimeout, DefaultConnectTimeout)
	}
}

func TestNewOptions_ConnectTimeoutOption(t *testing.T) {
	o, err := NewOptions("127.0.0.1:9000", 0, WithConnectTimeout(3*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if o.ConnectTimeout != 3*time.Second {
		t.Fatalf("ConnectTimeout = %v, want 3s", o.ConnectTimeout)
	}
}

func TestNewOptions_NonPositiveConnectTimeoutOptionIsError(t *testing.T) {
	for _, d := range []time.Duration{0, -time.Second} {
		if _, err := NewOptions("127.0.0.1:9000", 0, WithConnectTimeout(d)); err == nil {
			t.Fatalf("WithConnectTimeout(%v): expected error", d)
		}
	}
}

// nil 选项不算非法值（AGENTS「Option 非法值总则」②），跳过即可。
func TestNewOptions_NilOptionIsSkipped(t *testing.T) {
	o, err := NewOptions("127.0.0.1:9000", 0, nil, WithRPCTimeout(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if o.RPCTimeout != time.Second {
		t.Fatalf("RPCTimeout = %v, want 1s", o.RPCTimeout)
	}
}

// 观测性 suite 由调用方注入（如 kitexotel.NewClientTracingSuite()）：本包不绑定
// kitexotel，才能留在根模块而不破红线。缺省不装。
func TestNewOptions_SuiteOption(t *testing.T) {
	o, err := NewOptions("127.0.0.1:9000", 0)
	if err != nil {
		t.Fatal(err)
	}
	if o.Suite != nil {
		t.Fatalf("default Suite = %v, want nil", o.Suite)
	}

	fake := &fakeSuite{}
	o, err = NewOptions("127.0.0.1:9000", 0, WithSuite(fake))
	if err != nil {
		t.Fatal(err)
	}
	if o.Suite != fake {
		t.Fatalf("Suite = %p, want %p", o.Suite, fake)
	}

	// nil suite = 显式回退缺省，不算非法值。
	if _, err := NewOptions("127.0.0.1:9000", 0, WithSuite(nil)); err != nil {
		t.Fatalf("WithSuite(nil): unexpected error %v", err)
	}
}

type fakeSuite struct{}

func (*fakeSuite) Options() []client.Option { return nil }

func TestResolveDiscoveryName(t *testing.T) {
	for _, tc := range []struct {
		configured, fallback, want string
	}{
		{"nns-name", "default", "nns-name"},
		{"  nns-name  ", "default", "nns-name"},
		{"", "default", "default"},
		{"   ", "default", "default"},
		{"", "", ""},
	} {
		if got := ResolveDiscoveryName(tc.configured, tc.fallback); got != tc.want {
			t.Errorf("ResolveDiscoveryName(%q, %q) = %q, want %q", tc.configured, tc.fallback, got, tc.want)
		}
	}
}

// 静态回退路径：无 NNS 时走 WithHostPorts，预热只需解析实例、不建网络连接。
func TestClientOptions_FallbackAddrBuildsClient(t *testing.T) {
	const service = "fallback-addr-rpc"
	o, err := NewOptions("127.0.0.1:9100", 0)
	if err != nil {
		t.Fatal(err)
	}
	opts := append(ClientOptions(o), client.WithDestService(service), client.WithWarmingUp(&warmup.ClientOption{
		ErrorHandling:  warmup.FailFast,
		ResolverOption: &warmup.ResolverOption{Dests: []*rpcinfo.EndpointBasicInfo{{ServiceName: service}}},
	}))
	c, err := client.NewClient(&serviceinfo.ServiceInfo{ServiceName: service}, opts...)
	if err != nil {
		t.Fatalf("fallback client with warming: %v", err)
	}
	if closer, ok := c.(io.Closer); ok {
		t.Cleanup(func() { _ = closer.Close() })
	}
}

// 直接构造 Options（绕过 NewOptions）时，ClientOptions 对非正超时做归一化而非
// 把零值传给 kitex——两个超时字段口径一致，经 rpcTimeout/connectTimeout 单点。
func TestOptions_TimeoutNormalization(t *testing.T) {
	for _, tc := range []struct {
		name string
		o    *Options
		want time.Duration
	}{
		{"rpc zero", &Options{}, DefaultRPCTimeout},
		{"rpc negative", &Options{RPCTimeout: -time.Second}, DefaultRPCTimeout},
		{"rpc set", &Options{RPCTimeout: 3 * time.Second}, 3 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.o.rpcTimeout(); got != tc.want {
				t.Fatalf("rpcTimeout() = %v, want %v", got, tc.want)
			}
		})
	}
	for _, tc := range []struct {
		name string
		o    *Options
		want time.Duration
	}{
		{"connect zero", &Options{}, DefaultConnectTimeout},
		{"connect negative", &Options{ConnectTimeout: -time.Second}, DefaultConnectTimeout},
		{"connect set", &Options{ConnectTimeout: 3 * time.Second}, 3 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.o.connectTimeout(); got != tc.want {
				t.Fatalf("connectTimeout() = %v, want %v", got, tc.want)
			}
		})
	}
}
