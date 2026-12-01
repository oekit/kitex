package kitex

import (
	"testing"

	"github.com/oekit/nns"
)

// 本文件原经 nns/nacos + registry/nacos 门面构造 ServiceClient（nacos-sdk
// 重依赖，kitex#376 随治理族下沉移出根模块依赖面）——改走 nns 根包门面
// NewWithProvider + WithMockMode(true)（零第三方依赖的同一门面入口），
// 验收语义不变：门面暴露的 ServiceClient 可直接构造本包 Resolver/Registry。

// TestFacade_ServiceClientMakesKitexResolver 验证 NNS 门面暴露的 ServiceClient
// 可直接构造本包 Resolver（原 ekit nns 包验收测试，拆分后随适配器落位本仓，
// 避免对 ekit-kitex 的跨模块测试反向依赖）。
func TestFacade_ServiceClientMakesKitexResolver(t *testing.T) {
	c := nns.NewWithProvider([]nns.NNSOption{nns.WithMockMode(true)}, nil)

	r := NewResolver(c.ServiceClient())
	if r == nil {
		t.Fatal("expected non-nil kitex resolver")
	}
}

// TestFacade_ServiceClientMakesKitexRegistry 验证 NNS 门面暴露的 ServiceClient
// 可直接构造本包 Registry。
func TestFacade_ServiceClientMakesKitexRegistry(t *testing.T) {
	c := nns.NewWithProvider([]nns.NNSOption{nns.WithMockMode(true)}, nil)

	reg := NewRegistry(c.ServiceClient())
	if reg == nil {
		t.Fatal("expected non-nil kitex registry")
	}
}
