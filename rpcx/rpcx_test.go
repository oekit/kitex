package rpcx

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/rpcinfo"
	"github.com/cloudwego/kitex/pkg/serviceinfo"
	"github.com/cloudwego/kitex/pkg/warmup"
	nnsclient "github.com/oekit/nns/client"
	"github.com/oekit/registry"
	"github.com/oekit/registry/registrymocks"
)

// 同一个发现名可属于不同 NNS 客户端。预热只解析实例，不建立网络连接。
// 守卫 ClientOptions 里 lbcache.Cacheable=false 的决定：Kitex 按解析器名称跨
// 客户端共享负载均衡工厂，同名解析器若可缓存，会复用其他注册中心的实例。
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
