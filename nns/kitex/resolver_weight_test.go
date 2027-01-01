package kitex

import (
	"context"
	"slices"
	"testing"

	nnsclient "github.com/oekit/nns/client"
	regpkg "github.com/oekit/registry"
	registrymocks "github.com/oekit/registry/registrymocks"
)

// NewResolver 对 NNS→Kitex 的权重归一化：Weight<=0（含正小数截断为 0）回退
// regpkg.DefaultInstanceWeight，正整数原样保留，重复实例去重，且不改写
// provider 的输入切片；static 与 registry 两条发现链同口径。
// 自 Fuxi pkg/rpcx 迁入（kitex#554）：此前住在 rpcx 模块，守卫跑在错误的 CI job。
func TestResolver_Resolve_WeightNormalization(t *testing.T) {
	const name = "nns-kitex-weight-rpc"
	instances := []regpkg.Instance{
		{IP: "127.0.0.1", Port: 9101, Weight: 0},
		{IP: "127.0.0.1", Port: 9102, Weight: -1},
		{IP: "127.0.0.1", Port: 9103, Weight: 0.5},
		{IP: "127.0.0.1", Port: 9104, Weight: 42},
	}
	duplicate := regpkg.Instance{IP: "127.0.0.1", Port: 9104, Weight: 2}
	discoverer := &registrymocks.Discoverer{Instances: append(slices.Clone(instances), duplicate)}
	for _, tc := range []struct {
		name   string
		option nnsclient.ClientOption
	}{
		{"static", nnsclient.WithStaticInstances(name, instances)},
		{"registry", nnsclient.WithDiscoverer(discoverer)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc := nnsclient.New(tc.option)
			defer func() {
				if err := sc.Close(context.Background()); err != nil {
					t.Error(err)
				}
			}()
			resolver := NewResolver(sc)
			def := int(regpkg.DefaultInstanceWeight)
			want := []int{def, def, def, 42}
			for range 2 {
				result, err := resolver.Resolve(t.Context(), name)
				if err != nil {
					t.Fatal(err)
				}
				if len(result.Instances) != len(want) {
					t.Fatalf("got %d instances, want %d", len(result.Instances), len(want))
				}
				for i, inst := range result.Instances {
					if got := inst.Weight(); got != want[i] {
						t.Errorf("instance %d weight = %d, want %d", i, got, want[i])
					}
				}
			}
			if instances[0].Weight != 0 || instances[1].Weight != -1 ||
				discoverer.Instances[0].Weight != 0 || discoverer.Instances[1].Weight != -1 {
				t.Fatal("resolver modified the provider's input")
			}
		})
	}
}
