package nacosgov

import (
	"strings"
	"testing"

	"github.com/nacos-group/nacos-sdk-go/v2/clients/config_client"
)

// TestNewGovernanceConfig_RejectsTypedNilClient 钉住 #544：NewGovernanceConfig
// 的 nil 客户端守卫必须同时拦住无类型 nil 与 typed-nil
// （(*config_client.ConfigClient)(nil)）——接口恒等判定只挡前者，typed-nil
// 构造成功后首个治理订阅点（NewClientSuite + WithRetry → subscribe →
// ListenConfig）会在 nil 接收者上 panic。
func TestNewGovernanceConfig_RejectsTypedNilClient(t *testing.T) {
	var typedNil *config_client.ConfigClient
	cases := []struct {
		name string
		cli  config_client.IConfigClient
	}{
		{name: "untyped nil", cli: nil},
		{name: "typed-nil", cli: typedNil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, err := NewGovernanceConfig(tc.cli)
			if err == nil {
				t.Fatalf("expected error for %s client, got g=%+v err=nil", tc.name, g)
			}
			if g != nil {
				t.Errorf("expected nil GovernanceConfig on rejected client, got %+v", g)
			}
			if !strings.Contains(err.Error(), "config client must not be nil") {
				t.Errorf("err = %q, want must-not-be-nil contract", err.Error())
			}
		})
	}
}
