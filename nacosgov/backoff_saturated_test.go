package nacosgov

import (
	"testing"
	"time"
)

// TestGovernanceConfig_Backoff_Delegated 委托 retry.SaturatedBackoff 后的
// 语义钉（kitex#364）：attempts=1 返 base；defaulting（base<=0 / max<base）
// 保留本侧；巨大 attempts 封顶 max 不溢出（#283 护栏经由单源生效）。
func TestGovernanceConfig_Backoff_Delegated(t *testing.T) {
	t.Parallel()

	g := &GovernanceConfig{retryBase: time.Second, retryMax: 30 * time.Second}

	if got := g.backoffLocked(1); got != time.Second {
		t.Fatalf("attempts=1 应返 base: %v", got)
	}
	if got := g.backoffLocked(2); got != 2*time.Second {
		t.Fatalf("attempts=2 应返 2x: %v", got)
	}
	// max/2 门：attempts 大到必然封顶。
	if got := g.backoffLocked(64); got != 30*time.Second {
		t.Fatalf("大 attempts 应封顶 max: %v", got)
	}

	// defaulting：base<=0 → defaultRetryBase。
	g0 := &GovernanceConfig{}
	if got := g0.backoffLocked(1); got != defaultRetryBase {
		t.Fatalf("base<=0 应走 defaultRetryBase: %v", got)
	}
	// defaulting：max < base → defaultRetryMax。
	gBad := &GovernanceConfig{retryBase: time.Hour, retryMax: time.Second}
	if got := gBad.backoffLocked(1); got != defaultRetryMax {
		t.Fatalf("max<base 应走 defaultRetryMax: %v", got)
	}
}
