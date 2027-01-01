package rpcx

import (
	"context"
	"errors"
	"io"
	"slices"
	"testing"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/rpcinfo"
	"github.com/cloudwego/kitex/pkg/serviceinfo"
	"github.com/cloudwego/kitex/pkg/warmup"
	nnskitex "github.com/oekit/kitex/nns/kitex"
	nnsclient "github.com/oekit/nns/client"
	"github.com/oekit/registry"
	"github.com/oekit/registry/registrymocks"
)

// The platform delegates normalization to oekit. Exercise the actual NNS→Kitex
// conversion, including positive fractional weights which truncate to zero.
func TestNNSResolverWeights(t *testing.T) {
	const name = "fuxi-test-rpc"
	instances := []registry.Instance{
		{IP: "127.0.0.1", Port: 9101, Weight: 0},
		{IP: "127.0.0.1", Port: 9102, Weight: -1},
		{IP: "127.0.0.1", Port: 9103, Weight: 0.5},
		{IP: "127.0.0.1", Port: 9104, Weight: 42},
	}
	duplicate := registry.Instance{IP: "127.0.0.1", Port: 9104, Weight: 2}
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
			resolver := nnskitex.NewResolver(sc)
			for range 2 {
				result, err := resolver.Resolve(t.Context(), name)
				if err != nil {
					t.Fatal(err)
				}
				want := []int{DefaultWeight, DefaultWeight, DefaultWeight, 42}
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

// 同一个发现名可属于不同 NNS 客户端。预热只解析实例，不建立网络连接。
func TestNNSClientsDoNotShareDiscovery(t *testing.T) {
	const service = "cache-isolation-rpc"
	warm := func(option nnsclient.ClientOption) error {
		sc := nnsclient.New(option)
		t.Cleanup(func() { _ = sc.Close(context.Background()) })
		opts := ClientOptions(&Options{NNS: sc, RPCTimeout: DefaultRPCTimeout})
		opts = append(opts, client.WithDestService(service), client.WithWarmingUp(&warmup.ClientOption{
			ErrorHandling:  warmup.FailFast,
			ResolverOption: &warmup.ResolverOption{Dests: []*rpcinfo.EndpointBasicInfo{{ServiceName: service}}},
		}))
		c, err := client.NewClient(&serviceinfo.ServiceInfo{ServiceName: service}, opts...)
		if closer, ok := c.(io.Closer); ok {
			t.Cleanup(func() { _ = closer.Close() })
		}
		return err
	}
	if err := warm(nnsclient.WithStaticInstances(service, []registry.Instance{{IP: "127.0.0.1", Port: 9100}})); err != nil {
		t.Fatal(err)
	}
	unavailable := errors.New("second registry unavailable")
	err := warm(nnsclient.WithDiscoverer(&registrymocks.Discoverer{Err: unavailable}))
	if !errors.Is(err, unavailable) {
		t.Fatalf("expected the second registry's error, got %v", err)
	}
}
