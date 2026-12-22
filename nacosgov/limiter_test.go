package nacosgov

import (
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/kitex/pkg/limit"
)

// fakeUpdater 捕获 UpdateLimit 收到的配置。
type fakeUpdater struct {
	got   *limit.Option
	calls int
}

func (f *fakeUpdater) UpdateLimit(opt *limit.Option) bool {
	f.got = opt
	f.calls++
	return true
}

// TestLimiterController_ClearLimits 验证 {0,0} 会原样下发 UpdateLimit
// （kitex 语义 limit<=0 = 不限流），而不是被 Valid() 门禁静默丢弃——
// 否则一旦配置过限流就永远无法解除。
func TestLimiterController_ClearLimits(t *testing.T) {
	ctrl := &limiterController{dataID: "s.limit"}
	fake := &fakeUpdater{}
	ctrl.updateControl(fake)

	if !ctrl.apply(`{"connection_limit":0,"qps_limit":0}`) {
		t.Fatal("apply failed")
	}
	if fake.calls != 1 {
		t.Fatalf("expected UpdateLimit called once, got %d", fake.calls)
	}
	if fake.got == nil || fake.got.MaxConnections != 0 || fake.got.MaxQPS != 0 {
		t.Errorf("UpdateLimit got %+v, want {0,0}", fake.got)
	}
}

// TestLimiterController_PendingReplay 验证 server 就绪前收到的配置
// 会被暂存 pending 并在 UpdateControl 回放。
func TestLimiterController_PendingReplay(t *testing.T) {
	ctrl := &limiterController{dataID: "s.limit"}
	fake := &fakeUpdater{}

	if !ctrl.apply(`{"connection_limit":100,"qps_limit":2000}`) {
		t.Fatal("apply failed")
	}
	if fake.calls != 0 {
		t.Fatalf("expected no UpdateLimit before server starts, got %d calls", fake.calls)
	}

	ctrl.updateControl(fake)
	if fake.calls != 1 {
		t.Fatalf("expected pending config replayed once, got %d calls", fake.calls)
	}
	if fake.got == nil || fake.got.MaxConnections != 100 || fake.got.MaxQPS != 2000 {
		t.Errorf("UpdateLimit got %+v, want {100,2000}", fake.got)
	}
}

// blockingUpdater 按实际生效顺序记录 UpdateLimit；首个调用在记录前阻塞，
// 用于复现 updateControl 回放旧 pending 与并发 apply 的交错覆盖。
type blockingUpdater struct {
	mu      sync.Mutex
	calls   int
	history []limit.Option
	entered chan struct{}
	release chan struct{}
}

func newBlockingUpdater() *blockingUpdater {
	return &blockingUpdater{
		entered: make(chan struct{}, 1),
		release: make(chan struct{}),
	}
}

func (f *blockingUpdater) UpdateLimit(opt *limit.Option) bool {
	f.mu.Lock()
	f.calls++
	call := f.calls
	f.mu.Unlock()
	if call == 1 {
		f.entered <- struct{}{}
		<-f.release
	}
	f.mu.Lock()
	f.history = append(f.history, *opt)
	f.mu.Unlock()
	return true
}

// TestLimiterController_UpdateControlReplayNotOverwritten 回归：旧实现
// updateControl 释放锁后才回放 pending，与并发 apply 交错时旧配置可能
// 后写入覆盖新配置。锁内完成回放/下发后，旧 pending 先回放、新配置最后生效。
func TestLimiterController_UpdateControlReplayNotOverwritten(t *testing.T) {
	ctrl := &limiterController{dataID: "s.limit"}
	if !ctrl.apply(`{"connection_limit":100,"qps_limit":2000}`) {
		t.Fatal("seed pending apply failed")
	}
	fake := newBlockingUpdater()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ctrl.updateControl(fake)
	}()

	select {
	case <-fake.entered:
	case <-time.After(time.Second):
		t.Fatal("updateControl did not replay pending config")
	}

	applyDone := make(chan struct{})
	go func() {
		if !ctrl.apply(`{"connection_limit":300,"qps_limit":4000}`) {
			t.Error("apply newer config failed")
		}
		close(applyDone)
	}()

	// 给旧实现的「锁外回放 + 并发 apply」窗口留调度时间：修复后 apply
	// 在锁上等待回放结束，不会提前下发。
	time.Sleep(20 * time.Millisecond)
	close(fake.release)
	wg.Wait()

	select {
	case <-applyDone:
	case <-time.After(time.Second):
		t.Fatal("apply blocked after updateControl replay")
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.calls != 2 {
		t.Fatalf("UpdateLimit calls = %d, want 2", fake.calls)
	}
	last := fake.history[len(fake.history)-1]
	if last.MaxConnections != 300 || last.MaxQPS != 4000 {
		t.Errorf("last applied = %+v, want {300,4000} (newer config must win)", last)
	}
}

// TestLimiterController_BadJSON 验证解析失败不 panic 且不下发。
func TestLimiterController_BadJSON(t *testing.T) {
	ctrl := &limiterController{dataID: "s.limit"}
	fake := &fakeUpdater{}
	ctrl.updateControl(fake)

	if ctrl.apply("not-json{") {
		t.Error("apply(bad json) should report failure")
	}
	if fake.calls != 0 {
		t.Errorf("expected no UpdateLimit on bad JSON, got %d calls", fake.calls)
	}
}
