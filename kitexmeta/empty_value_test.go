package kitexmeta

// #425 的钉子：extractor 返回 ok=true 但键/值为空时，上游 metainfo 的
// WithPersistentValue 是**静默 no-op**（len(k)==0 || len(v)==0 直接不写）——
// 注入无声失败、中间件层零信号，业务自定义键静默断链。本包必须为此留
// 一条可见告警。

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/oekit/logx"
)

// captureLogs 把全局默认 logger 换成写入 buffer 的 slog 后端，返回 buffer。
//
// Delegating 的解析路径是 Default().WithAttrs(...) ⇒ 每次调用都落回当前
// 默认 logger，换掉默认即可捕获（与 data/twolevel 的 warnRecorder 同思路）。
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := logx.Default()
	logx.SetDefault(logx.NewSlogLogger("kitexmeta-test",
		logx.WithHandler(slog.NewTextHandler(&buf, nil))))
	t.Cleanup(func() { logx.SetDefault(prev) })
	return &buf
}

// TestWithMetaKeyExtractors_EmptyValueWarns 钉 #425：
//   - 空键 / 空值的 extractor 必须各留一条 Warn（注入无声失败的可发现信号）；
//   - 正常键照常注入（不被牵连）；
//   - 每 extractor 只报一次（不逐请求刷屏）。
func TestWithMetaKeyExtractors_EmptyValueWarns(t *testing.T) {
	buf := captureLogs(t)
	builder := WithMetaKeyExtractors(
		func(ctx context.Context) (string, string, bool) { return "", "v", true },
		func(ctx context.Context) (string, string, bool) { return "x-user-id", "", true },
		func(ctx context.Context) (string, string, bool) { return "x-space-code", "s1", true },
	)
	mw := builder(context.Background())
	fake := &fakeEndpoint{}
	wrapped := mw(fake.invoke)

	if err := wrapped(context.Background(), nil, nil); err != nil {
		t.Fatalf("wrapped err = %v", err)
	}

	if got, _ := metainfo.GetPersistentValue(fake.gotCtx, "x-space-code"); got != "s1" {
		t.Fatalf("x-space-code = %q, want s1（正常键必须照常注入）", got)
	}
	if got, _ := metainfo.GetPersistentValue(fake.gotCtx, "x-user-id"); got != "" {
		t.Fatalf("x-user-id = %q, want 空（空值注入是上游 no-op）", got)
	}

	out := buf.String()
	n := strings.Count(out, "extractor 返回空键或空值")
	if n != 2 {
		t.Fatalf("空值告警条数 = %d, want 2（两个坏 extractor 各一条）；日志：%s", n, out)
	}

	// 第二次调用：不得再新增告警（每 extractor 一次，不逐请求刷屏）。
	if err := wrapped(context.Background(), nil, nil); err != nil {
		t.Fatalf("second wrapped err = %v", err)
	}
	n2 := strings.Count(buf.String(), "extractor 返回空键或空值")
	if n2 != n {
		t.Fatalf("空值告警条数 %d → %d，want 不变（每 extractor 只报一次）", n, n2)
	}
}

// TestWithMetaKeyExtractors_NoWarnOnValid 回归锚：全部 extractor 返回合法
// 键值时不得产生任何空值告警（告警面不能泛化到正常路径）。
func TestWithMetaKeyExtractors_NoWarnOnValid(t *testing.T) {
	buf := captureLogs(t)
	builder := WithMetaKeyExtractors(
		func(ctx context.Context) (string, string, bool) { return "x-user-id", "u1", true },
		func(ctx context.Context) (string, string, bool) { return "", "", false },
	)
	mw := builder(context.Background())
	fake := &fakeEndpoint{}
	wrapped := mw(fake.invoke)

	if err := wrapped(context.Background(), nil, nil); err != nil {
		t.Fatalf("wrapped err = %v", err)
	}
	if got, _ := metainfo.GetPersistentValue(fake.gotCtx, "x-user-id"); got != "u1" {
		t.Fatalf("x-user-id = %q, want u1", got)
	}
	if out := buf.String(); strings.Contains(out, "extractor 返回空键或空值") {
		t.Fatalf("合法键值不得产生空值告警；日志：%s", out)
	}
}
