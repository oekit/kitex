package nacosgov

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/oekit/core/lifecycle"
)

// --- 测试替身 ---

// recordingApp 是 [lifecycle.App] 的记录替身：只记录 AddResource 的调用序
// （资源名 + closer），供注册序/幂等断言。
type recordingApp struct {
	mu      sync.Mutex
	names   []string
	closers []func(context.Context) error
}

func (a *recordingApp) Context() context.Context { return context.Background() }

func (a *recordingApp) AddResource(name string, closer func(context.Context) error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.names = append(a.names, name)
	a.closers = append(a.closers, closer)
}

func (a *recordingApp) AddResourceTimeout(name string, _ time.Duration, closer func(context.Context) error) {
	a.AddResource(name, closer)
}
func (a *recordingApp) GoBackground(string, func(context.Context)) {}
func (a *recordingApp) RequestShutdown()                           {}

func (a *recordingApp) snapshot() ([]string, []func(context.Context) error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.names...), append([]func(context.Context) error(nil), a.closers...)
}

// managerAppFIFO 把 AddResource 直落 Manager.Add（PhaseDefault FIFO）——
// 裸 lifecycle.Manager 宿主的映射形态。
type managerAppFIFO struct{ mgr *lifecycle.Manager }

func (a *managerAppFIFO) Context() context.Context { return context.Background() }
func (a *managerAppFIFO) AddResource(name string, closer func(context.Context) error) {
	a.mgr.Add(name, closer, 0)
}
func (a *managerAppFIFO) AddResourceTimeout(name string, _ time.Duration, closer func(context.Context) error) {
	a.AddResource(name, closer)
}
func (a *managerAppFIFO) GoBackground(string, func(context.Context)) {}
func (a *managerAppFIFO) RequestShutdown()                           {}

// managerAppLIFO 复刻 bootstrap.App 的资源映射（app.go：AddResource →
// Manager.AddInPhase(lifecycle.PhaseClose)），PhaseClose 逆序窗按注册逆序消费。
type managerAppLIFO struct{ mgr *lifecycle.Manager }

func (a *managerAppLIFO) Context() context.Context { return context.Background() }
func (a *managerAppLIFO) AddResource(name string, closer func(context.Context) error) {
	a.mgr.AddInPhase(lifecycle.PhaseClose, name, closer, 0)
}
func (a *managerAppLIFO) AddResourceTimeout(name string, _ time.Duration, closer func(context.Context) error) {
	a.AddResource(name, closer)
}
func (a *managerAppLIFO) GoBackground(string, func(context.Context)) {}
func (a *managerAppLIFO) RequestShutdown()                           {}

// newWiringGov 构造带健康订阅的 GovernanceConfig（stub 默认 GetConfig 返回
// 空内容、ListenConfig 成功 ⇒ subscribe 成功、Degraded()==false），Close 后
// 状态翻为 degraded——用 Degraded() 的翻转作为 gov.Close 确被调用的记号。
func newWiringGov(t *testing.T) *GovernanceConfig {
	t.Helper()
	g, err := NewGovernanceConfig(&stubConfigClient{})
	if err != nil {
		t.Fatalf("NewGovernanceConfig: %v", err)
	}
	t.Cleanup(func() { _ = g.Close(context.Background()) })
	return g
}

// newWiringSuite 构造带 retry 订阅的 ClientSuite，并在 closer 链尾注入记序
// fake：fake 执行时快照 gov.Degraded()（gov.Close 的同步翻转信号），
// 借此验证 Manager.Shutdown 下 gov/suite 的实际执行序。
func newWiringSuite(t *testing.T, gov *GovernanceConfig, clientSvc, serverSvc string, order *[]string) *ClientSuite {
	t.Helper()
	s := NewClientSuite(clientSvc, serverSvc, gov, WithRetry())
	st, ok := gov.SubscriptionState(clientSvc + "." + serverSvc + ".retry")
	if !ok || !st.Active {
		t.Fatalf("expected healthy retry subscription after suite construction, got ok=%v st=%+v", ok, st)
	}
	s.closers = append(s.closers, func() error {
		*order = append(*order, "suite:govDegraded="+boolStr(gov.Degraded()))
		return nil
	})
	return s
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// --- RunWithGovernance：参数校验 ---

// TestRunWithGovernance_NilArgs 验证 nil 参数 fail-fast，且全校验先于接线
// （不留下半接线状态）。
func TestRunWithGovernance_NilArgs(t *testing.T) {
	app := &recordingApp{}
	g := newWiringGov(t)

	if err := RunWithGovernance(nil, g); err == nil {
		t.Error("expected error for nil app, got nil")
	}
	if err := RunWithGovernance(app, nil); err == nil {
		t.Error("expected error for nil gov, got nil")
	}
	if err := RunWithGovernance(app, g, nil); err == nil {
		t.Error("expected error for nil suite element, got nil")
	}

	names, _ := app.snapshot()
	if len(names) != 0 {
		t.Errorf("failed calls must not register anything, got %v", names)
	}
}

// --- RunWithGovernance：注册序 ---

// TestRunWithGovernance_RegistersGovThenSuite 钉注册序：先 gov 后 suite
// （执行序由宿主资源窗语义决定，见 FIFO/LIFO 两个 Shutdown 测试）；接线本身
// 不产生订阅面副作用。
func TestRunWithGovernance_RegistersGovThenSuite(t *testing.T) {
	app := &recordingApp{}
	g := newWiringGov(t)
	var order []string
	s := newWiringSuite(t, g, "c", "echo-service", &order)

	if err := RunWithGovernance(app, g, s); err != nil {
		t.Fatalf("RunWithGovernance: %v", err)
	}

	names, closers := app.snapshot()
	if len(names) != 2 {
		t.Fatalf("expected 2 registered resources, got %d: %v", len(names), names)
	}
	if names[0] != govResourceName {
		t.Errorf("expected gov closer registered first as %q, got %q", govResourceName, names[0])
	}
	if names[1] != govSuiteResourcePrefix+":echo-service" {
		t.Errorf("expected suite closer registered second as %q, got %q",
			govSuiteResourcePrefix+":echo-service", names[1])
	}
	for i, c := range closers {
		if c == nil {
			t.Errorf("resource %q registered nil closer", names[i])
		}
	}

	// 接线是无副作用的：订阅健康面不变。
	if g.Degraded() {
		t.Error("wiring must not touch subscriptions, gov unexpectedly degraded")
	}
}

// TestRunWithGovernance_GovOnly 验证纯 server/limiter 场景（无 ClientSuite）
// 仅接线 gov。
func TestRunWithGovernance_GovOnly(t *testing.T) {
	app := &recordingApp{}
	g := newWiringGov(t)

	if err := RunWithGovernance(app, g); err != nil {
		t.Fatalf("RunWithGovernance: %v", err)
	}

	names, _ := app.snapshot()
	if len(names) != 1 || names[0] != govResourceName {
		t.Fatalf("expected exactly [%s], got %v", govResourceName, names)
	}
}

// TestRunWithGovernance_MultiSuiteDistinctNames 多 suite（共享同一 gov 的
// 常规形态）各注册一条，日志名按下游服务名区分。
func TestRunWithGovernance_MultiSuiteDistinctNames(t *testing.T) {
	app := &recordingApp{}
	g := newWiringGov(t)
	var order []string
	sa := newWiringSuite(t, g, "c", "svc-a", &order)
	sb := newWiringSuite(t, g, "c", "svc-b", &order)

	if err := RunWithGovernance(app, g, sa, sb); err != nil {
		t.Fatalf("RunWithGovernance: %v", err)
	}

	names, _ := app.snapshot()
	want := []string{govResourceName,
		govSuiteResourcePrefix + ":svc-a", govSuiteResourcePrefix + ":svc-b"}
	if len(names) != len(want) {
		t.Fatalf("expected %v, got %v", want, names)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Errorf("resource[%d]: expected %q, got %q", i, want[i], names[i])
		}
	}
}

// --- RunWithGovernance：幂等（重复 Run 不双注册） ---

// TestRunWithGovernance_Idempotent_ReRunNoDoubleRegistration 钉幂等契约：
// bootstrap AddResource / Manager.Add 都是 append-only 无去重，重复调用对
// 已接线组件必须是 no-op；混入新 suite 时只增量注册新 suite、gov 不重注册。
func TestRunWithGovernance_Idempotent_ReRunNoDoubleRegistration(t *testing.T) {
	app := &recordingApp{}
	g := newWiringGov(t)
	var order []string
	sa := newWiringSuite(t, g, "c", "svc-a", &order)

	if err := RunWithGovernance(app, g, sa); err != nil {
		t.Fatalf("first RunWithGovernance: %v", err)
	}
	if err := RunWithGovernance(app, g, sa); err != nil {
		t.Fatalf("second RunWithGovernance (identical args): %v", err)
	}

	names, _ := app.snapshot()
	if len(names) != 2 {
		t.Fatalf("repeated Run must not double-register, got %v", names)
	}

	// 第三次：同一 gov + 新 suite —— gov 闸命中跳过，新 suite 增量注册。
	sb := newWiringSuite(t, g, "c", "svc-b", &order)
	if err := RunWithGovernance(app, g, sb); err != nil {
		t.Fatalf("third RunWithGovernance (new suite): %v", err)
	}

	names, _ = app.snapshot()
	if len(names) != 3 {
		t.Fatalf("expected incremental wiring of new suite only, got %v", names)
	}
	govCount := 0
	for _, n := range names {
		if n == govResourceName {
			govCount++
		}
	}
	if govCount != 1 {
		t.Errorf("gov must be wired exactly once, got %d", govCount)
	}
}

// --- RunWithGovernance：Manager.Shutdown 执行序（fake closer 记序） ---

// TestRunWithGovernance_ManagerShutdown_FIFO_GovThenSuite 裸 lifecycle.Manager
// 宿主（PhaseDefault FIFO）：执行序 = 注册序，gov.Close → suite.Close →
// client closer。suite 注入的 fake closer 执行时 gov 已断（Degraded 翻转）。
func TestRunWithGovernance_ManagerShutdown_FIFO_GovThenSuite(t *testing.T) {
	mgr := lifecycle.New(0)
	app := &managerAppFIFO{mgr: mgr}
	g := newWiringGov(t)
	var order []string
	s := newWiringSuite(t, g, "c", "echo-service", &order)

	if err := RunWithGovernance(app, g, s); err != nil {
		t.Fatalf("RunWithGovernance: %v", err)
	}
	app.AddResource("echo-client", func(context.Context) error {
		order = append(order, "client")
		return nil
	})

	mgr.Shutdown(context.Background())

	want := []string{"suite:govDegraded=true", "client"}
	if len(order) != len(want) {
		t.Fatalf("expected close order %v, got %v", want, order)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Errorf("close order[%d]: expected %q, got %q", i, want[i], order[i])
		}
	}
	// gov.Close 确被 Manager 调用：订阅状态翻为 degraded（含注入的 retry 订阅）。
	if !g.Degraded() {
		t.Error("expected gov closed (degraded) after Manager.Shutdown")
	}
}

// TestRunWithGovernance_ManagerShutdown_LIFO_SuiteBeforeGov bootstrap.App
// 宿主的映射形态（AddResource → PhaseClose 逆序窗）：执行序 client closer →
// suite.Close → gov.Close——suite 在 gov 之前收尾（依赖反向释放），且严格
// 晚于 client（调用序契约：先接线后注册资源 ⇒ 治理面落关停尾窗）。
func TestRunWithGovernance_ManagerShutdown_LIFO_SuiteBeforeGov(t *testing.T) {
	mgr := lifecycle.New(0)
	app := &managerAppLIFO{mgr: mgr}
	g := newWiringGov(t)
	var order []string
	s := newWiringSuite(t, g, "c", "echo-service", &order)

	// ① 先接线（注册位次最靠前 ⇒ 执行位次最靠后）
	if err := RunWithGovernance(app, g, s); err != nil {
		t.Fatalf("RunWithGovernance: %v", err)
	}
	// ② 后注册 client closer（⇒ 先执行）
	app.AddResource("echo-client", func(context.Context) error {
		order = append(order, "client")
		return nil
	})

	mgr.Shutdown(context.Background())

	want := []string{"client", "suite:govDegraded=false"}
	if len(order) != len(want) {
		t.Fatalf("expected close order %v, got %v", want, order)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Errorf("close order[%d]: expected %q, got %q", i, want[i], order[i])
		}
	}
	// suite 执行时 gov 尚未断（suite → gov 的逆序执行），Shutdown 完成后 gov 已断。
	if !g.Degraded() {
		t.Error("expected gov closed (degraded) after Manager.Shutdown")
	}
}

// --- 不接线时不受影响 ---

// TestNoWiring_NotAffected 验证未调用 RunWithGovernance 时，宿主关停完全不
// 触碰治理组件：gov 订阅健康面原样（不降级）、suite 的 closer 链不被调用。
func TestNoWiring_NotAffected(t *testing.T) {
	mgr := lifecycle.New(0)
	g := newWiringGov(t)
	var order []string
	s := newWiringSuite(t, g, "c", "echo-service", &order)
	_ = s // 故意不接线：suite 存在于进程内但未挂进宿主生命周期

	mgr.Add("unrelated", func(context.Context) error { return nil }, 0)
	mgr.Shutdown(context.Background())

	if g.Degraded() {
		t.Error("gov must be untouched without wiring, unexpectedly degraded")
	}
	st, ok := g.SubscriptionState("c.echo-service.retry")
	if !ok || !st.Active {
		t.Errorf("subscription must remain healthy without wiring, got ok=%v st=%+v", ok, st)
	}
	if len(order) != 0 {
		t.Errorf("suite closers must not run without wiring, got %v", order)
	}
}
