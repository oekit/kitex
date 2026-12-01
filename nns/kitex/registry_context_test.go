package kitex

import (
	"context"
	"net"
	"sync"
	"testing"

	kregistry "github.com/cloudwego/kitex/pkg/registry"
	nnsclient "github.com/oekit/nns/client"
	ereg "github.com/oekit/registry"
)

// ctxRecordingRegistrar 记录 Register/Deregister 收到的 ctx：钉住
// ContextRegistry 扩展点的 ctx 透传。
type ctxRecordingRegistrar struct {
	mu       sync.Mutex
	regCtx   context.Context
	deregCtx context.Context
}

func (r *ctxRecordingRegistrar) Register(ctx context.Context, _ ereg.Instance) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.regCtx = ctx
	return nil
}

func (r *ctxRecordingRegistrar) Deregister(ctx context.Context, _ ereg.Instance) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.deregCtx = ctx
	return nil
}

func (r *ctxRecordingRegistrar) snapshot() (regCtx, deregCtx context.Context) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.regCtx, r.deregCtx
}

// TestRegistry_RegisterContext_PassesCtx 钉住 ctx 透传（第七轮审计 Lane3
// P3 裁决：补 hertz/nns ContextRegistry 的 kitex 对称扩展）：Register/
// Deregister 固定用 context.Background()（接口无 ctx，框架在 server.Start/
// Stop 调用，单源内部补预算）；需要取消/超时的场景用
// RegisterContext/DeregisterContext 显式传 ctx——调用方 ctx 值必须原样
// 到达底层 Registrar（直调透传，不叠加预算）。
func TestRegistry_RegisterContext_PassesCtx(t *testing.T) {
	fr := &ctxRecordingRegistrar{}
	nnsc := nnsclient.New(nnsclient.WithRegistrar(fr))
	defer func() { _ = nnsc.Close(context.Background()) }()

	reg := NewRegistry(nnsc)

	type ctxKey struct{}
	ctx := context.WithValue(context.Background(), ctxKey{}, "v")
	info := &kregistry.Info{
		ServiceName: "ctx-svc",
		Addr:        &net.TCPAddr{IP: net.ParseIP("10.0.0.1"), Port: 8080},
	}

	if err := reg.RegisterContext(ctx, info); err != nil {
		t.Fatalf("RegisterContext: %v", err)
	}
	if err := reg.DeregisterContext(ctx, info); err != nil {
		t.Fatalf("DeregisterContext: %v", err)
	}

	regCtx, deregCtx := fr.snapshot()
	if regCtx == nil {
		t.Fatal("RegisterContext must reach the registrar with a ctx")
	}
	if got := regCtx.Value(ctxKey{}); got != "v" {
		t.Errorf("register ctx value = %v, want \"v\"", got)
	}
	if dl, ok := regCtx.Deadline(); ok {
		t.Errorf("RegisterContext ctx 不应被叠加预算（调用方管理），却带 deadline %v", dl)
	}
	if deregCtx == nil {
		t.Fatal("DeregisterContext must reach the registrar with a ctx")
	}
	if got := deregCtx.Value(ctxKey{}); got != "v" {
		t.Errorf("deregister ctx value = %v, want \"v\"", got)
	}
	if dl, ok := deregCtx.Deadline(); ok {
		t.Errorf("DeregisterContext ctx 不应被叠加预算（调用方管理），却带 deadline %v", dl)
	}
}

// TestRegistry_ImplementsContextRegistry 静态断言：Registry 同时满足
// kitex 的 kregistry.Registry 与本包的 ContextRegistry（带 ctx 的扩展点）。
func TestRegistry_ImplementsContextRegistry(t *testing.T) {
	var _ kregistry.Registry = (*Registry)(nil)
	var _ ContextRegistry = (*Registry)(nil)
}
