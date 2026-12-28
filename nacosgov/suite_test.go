package nacosgov

import (
	"net"
	"testing"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/server"
)

func TestClientSuite_OptionsReturnsSlice(t *testing.T) {
	s := &ClientSuite{}
	if result := s.Options(); len(result) != 0 {
		t.Fatalf("expected 0 options, got %d", len(result))
	}
}

func TestServerSuite_OptionsReturnsSlice(t *testing.T) {
	s := &ServerSuite{}
	if result := s.Options(); len(result) != 0 {
		t.Fatalf("expected 0 options, got %d", len(result))
	}
}

// TestClientSuite_OptionsReturnsClone 钉住 #535：Options() 返回快照，消费方
// 就地改写返回值（opts[0] = ...）不得改写 Suite 内部 opts，后续消费方拿到
// 的仍是原始配置。
func TestClientSuite_OptionsReturnsClone(t *testing.T) {
	s := &ClientSuite{opts: []client.Option{client.WithHostPorts("127.0.0.1:8888")}}
	got := s.Options()
	if len(got) != 1 || got[0].F == nil {
		t.Fatalf("Options() = %v, want 1 original option", got)
	}
	if &got[0] == &s.opts[0] {
		t.Fatal("ClientSuite.Options() returned internal opts slice reference (mutation would leak into suite)")
	}
	got[0] = client.Option{} // 消费方 A 就地改写
	if s.opts[0].F == nil {
		t.Fatal("ClientSuite.opts was mutated through Options() return value")
	}
	again := s.Options()
	if len(again) != 1 || again[0].F == nil {
		t.Fatalf("subsequent Options() = %v, want untouched original option", again)
	}
}

// TestServerSuite_OptionsReturnsClone 钉住 #535：ServerSuite 同口径返回快照。
func TestServerSuite_OptionsReturnsClone(t *testing.T) {
	s := &ServerSuite{opts: []server.Option{
		server.WithServiceAddr(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0}),
		server.WithExitWaitTime(time.Second),
	}}
	got := s.Options()
	if len(got) != 2 || got[0].F == nil || got[1].F == nil {
		t.Fatalf("Options() = %v, want 2 original options", got)
	}
	if &got[0] == &s.opts[0] {
		t.Fatal("ServerSuite.Options() returned internal opts slice reference (mutation would leak into suite)")
	}
	got[0] = server.Option{} // 消费方 A 就地改写
	if s.opts[0].F == nil {
		t.Fatal("ServerSuite.opts was mutated through Options() return value")
	}
	again := s.Options()
	if len(again) != 2 || again[0].F == nil {
		t.Fatalf("subsequent Options() = %v, want untouched original options", again)
	}
}

// TestNewClientSuite_NilGov_NoPolicies 未显式启用策略时 nil gov 仍可构造
// 空 Suite（不 panic）。
func TestNewClientSuite_NilGov_NoPolicies(t *testing.T) {
	suite := NewClientSuite("client-svc", "server-svc", nil)
	if suite == nil {
		t.Fatal("expected non-nil suite")
	}
	if n := len(suite.Options()); n != 0 {
		t.Fatalf("expected 0 options, got %d", n)
	}
}

// TestNewClientSuite_NilGov_FailFast 回归（#315）：nil gov + 显式策略必须
// 构造期 panic，而不是旧实现的 Warn 后静默不装（治理层全裸奔）。
func TestNewClientSuite_NilGov_FailFast(t *testing.T) {
	cases := []struct {
		name string
		opt  ClientSuiteOption
	}{
		{"retry", WithRetry()},
		{"rpc_timeout", WithRPCTimeout()},
		{"circuit_breaker", WithCircuitBreaker()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r == nil {
					t.Fatalf("NewClientSuite(nil, %s) must panic", tc.name)
				}
			}()
			NewClientSuite("client-svc", "server-svc", nil, tc.opt)
		})
	}
}

// TestNewServerSuite_NilGov_NoPolicies 未启用 limiter 时 nil gov 可构造空 Suite。
func TestNewServerSuite_NilGov_NoPolicies(t *testing.T) {
	suite := NewServerSuite("server-svc", nil)
	if suite == nil {
		t.Fatal("expected non-nil suite")
	}
	if n := len(suite.Options()); n != 0 {
		t.Fatalf("expected 0 options, got %d", n)
	}
}

// TestNewServerSuite_NilGov_FailFast 回归（#315）：nil gov + WithLimiter 必须
// 构造期 panic。
func TestNewServerSuite_NilGov_FailFast(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("NewServerSuite(nil, WithLimiter()) must panic")
		}
	}()
	NewServerSuite("server-svc", nil, WithLimiter())
}

func TestWithRetry_SetsConfig(t *testing.T) {
	cfg := &clientSuiteConfig{}
	WithRetry()(cfg)
	if !cfg.retryEnabled {
		t.Error("expected retryEnabled to be true")
	}
}

func TestWithRPCTimeout_SetsConfig(t *testing.T) {
	cfg := &clientSuiteConfig{}
	WithRPCTimeout()(cfg)
	if !cfg.rpcTimeoutEnabled {
		t.Error("expected rpcTimeoutEnabled to be true")
	}
}

func TestWithCircuitBreaker_SetsConfig(t *testing.T) {
	cfg := &clientSuiteConfig{}
	WithCircuitBreaker()(cfg)
	if !cfg.circuitBreakEnabled {
		t.Error("expected circuitBreakEnabled to be true")
	}
}

func TestWithLimiter_SetsConfig(t *testing.T) {
	cfg := &serverSuiteConfig{}
	WithLimiter()(cfg)
	if !cfg.limiterEnabled {
		t.Error("expected limiterEnabled to be true")
	}
}
