package nns

import (
	"context"
	"time"

	kregistry "github.com/cloudwego/kitex/pkg/registry"
	nnsclient "github.com/oekit/nns/client"
	nnsreg "github.com/oekit/nns/registry"
	ekiterr "github.com/oekit/pkg/errors"
	ereg "github.com/oekit/registry"
)

// Register/Deregister 的缺省单次预算（#212，与 registry/kitex 的 #191 同
// 根因同口径）：kitex 的 kregistry.Registry 接口无 ctx，框架在 server.Start
// 后自动 Register、server.Stop 时 Deregister——不设预算则底层 Registrar
// （如 nacosimpl 经 invokeWithCtx 竞速）拿到的 ctx 永无截止时间，注册中心
// 不可达时（反）注册退化为 SDK 内部阻塞时长，拖住整个优雅关停序列。缺省
// 3s，单源 sdbridge.DefaultRegisterBudget（#216），现由
// nnsregistry.RegisterCore 构造内置。

// Registry 包装 nns ServiceClient，实现 Kitex [kregistry.Registry]。
//
// 薄壳化（治理审计「nns registry 下沉」）：配置面（权重/服务名兜底、单次
// 预算）与执行骨架（服务名三级兜底链、Info→Instance 构造、mock/降级门控、
// 预算化 (反)注册）已收口单源 [nnsreg.RegisterCore]（github.com/oekit/nns/
// registry，与 hertz/nns 同源）；本类型只保留 Kitex 特化面——
// kregistry.Registry 接口满足、kregistry.Info 转换与带 ctx 的扩展点。
//
// 与 registry/kitex（薄适配，直接调 registrar）不同，本 adapter 使用
// ServiceClient 注册到其 registrar 接口，支持 mock 模式（registrar 为 nil
// 时静默跳过）。
//
// 导出为具体类型（而非只返回接口）：Kitex 的 kregistry.Registry 接口没有
// ctx 形参，本类型额外提供带 ctx 的
// [Registry.RegisterContext] / [Registry.DeregisterContext]
// （hertz/nns 同形态的对称扩展）。
type Registry struct {
	core *nnsreg.RegisterCore
}

var _ kregistry.Registry = (*Registry)(nil)

// ContextRegistry 是带 ctx 的注册扩展点：Kitex 的 kregistry.Registry
// 接口没有 ctx 形参（框架在 server.Start 后自动 Register、server.Stop 时
// Deregister），需要取消/超时的场景用本接口显式传 ctx。hertz/nns 同名
// 扩展点的 Kitex 对称面。
type ContextRegistry interface {
	// RegisterContext 带 ctx 注册服务实例。
	RegisterContext(ctx context.Context, info *kregistry.Info) error
	// DeregisterContext 带 ctx 注销服务实例。
	DeregisterContext(ctx context.Context, info *kregistry.Info) error
}

var _ ContextRegistry = (*Registry)(nil)

// RegistryOption 是 NewRegistry 的配置选项函数类型；下沉后即为
// [nnsreg.RegisterOption] 的别名（单源选项集，hertz/nns 同一类型）。
type RegistryOption = nnsreg.RegisterOption

// WithDefaultWeight 设置当 Kitex Info.Weight 为 0 时使用的默认权重。
// 缺省值 [ereg.DefaultInstanceWeight]（10）。语义单源见 [nnsreg.WithDefaultWeight]。
func WithDefaultWeight(w int) RegistryOption {
	return nnsreg.WithDefaultWeight(w)
}

// WithDefaultServiceName 设置 kregistry.Info.ServiceName 为空时的兜底服务名，
// 优先于 ServiceClient Init 声明的自身服务名。
//
// Kitex 填进 kregistry.Info.ServiceName 的值与 ServiceInfo.ServiceName 不同源，
// 实测会是空串（#93）；不兜底则 sdbridge.ToInstance 直接报
// "registry: service name is empty"，注册失败导致服务端进程起来就退出。
// 语义单源见 [nnsreg.WithDefaultServiceName]。
func WithDefaultServiceName(name string) RegistryOption {
	return nnsreg.WithDefaultServiceName(name)
}

// WithRegisterTimeout 设置 Register 的单次预算（#212）。缺省 3s
// （RegisterCore 构造内置 sdbridge.DefaultRegisterBudget）。d <= 0 构造期
// panic（fail-fast，前缀统一为 "nns registry: ..."）。语义单源见
// [nnsreg.WithRegisterTimeout]。
func WithRegisterTimeout(d time.Duration) RegistryOption {
	return nnsreg.WithRegisterTimeout(d)
}

// WithDeregisterTimeout 设置 Deregister 的单次预算（#212）。语义与约束同
// [WithRegisterTimeout]；本预算应小于 bootstrap 给关停 closer 的超时。
// 语义单源见 [nnsreg.WithDeregisterTimeout]。
func WithDeregisterTimeout(d time.Duration) RegistryOption {
	return nnsreg.WithDeregisterTimeout(d)
}

// NewRegistry 创建基于 NNS ServiceClient 的 Kitex Registry。
//
// 返回的 Registry 可直接传给 Kitex Server 的 server.WithRegistry 选项。
// c 为 nil 时构造期 panic fail-fast（hertz#219 孪生口径，#216/#289）——
// 配置错误启动即暴露，避免拖到框架内部 goroutine 才炸出「未知来源 panic」。
// 判定用手写 c == nil 而非 sdbridge.EnsureNotNil：c 是具体类型指针，
// 类型化 nil 指针装箱进 any 后 `dep == nil` 恒为 false（EnsureNotNil 文档
// 明示的范围外形态，hertz/nns 侧注释点名过本坑）——EnsureNotNil 只适用于
// 接口依赖。本层预检保留历史 panic 文案（#289）。
//
// ⚠️ 返回类型为具体类型 *Registry（实现 kregistry.Registry 接口）：为的
// 是让带 ctx 的注册方法（ContextRegistry 扩展点）可直接调用（hertz/nns
// 同款口径）。
func NewRegistry(c *nnsclient.ServiceClient, opts ...RegistryOption) *Registry {
	if c == nil {
		panic("nns-kitex: NewRegistry: client 不能为 nil（构造期 fail-fast，#289）")
	}
	return &Registry{core: nnsreg.NewServiceClientCore(c, opts...)}
}

// Register 将 Kitex 服务实例注册到 NNS 注册中心。
//
// info==nil 校验留在薄壳（框架参数，历史文案不变）；服务名三级兜底 +
// weight 兜底 + tags 保留委托单源 [nnsreg.RegisterCore.BuildInstance]；
// mock/降级门控与单次预算（#212 → #216 单源收口
// sdbridge.RegisterWithBudget）委托 [nnsreg.RegisterCore.RegisterInstance]
// ——接口无 ctx，单源内部补 Background + 预算，底层 Registrar 的取消/超时
// 语义自此生效。错误前缀统一为 "nns registry: "（原 "nns-kitex registry: "）。
// 需要取消/超时控制的场景用 [Registry.RegisterContext]。
func (r *Registry) Register(info *kregistry.Info) error {
	inst, err := r.buildInstance(info)
	if err != nil {
		return err
	}
	return r.core.RegisterInstance(context.Background(), inst)
}

// RegisterContext 与 [Registry.Register] 同语义，但显式传入 ctx
// （可取消/超时）。ctx 完全由调用方管理（直调透传，不叠加预算），
// 走单源 [nnsreg.RegisterCore.RegisterInstanceContext]。
func (r *Registry) RegisterContext(ctx context.Context, info *kregistry.Info) error {
	inst, err := r.buildInstance(info)
	if err != nil {
		return err
	}
	return r.core.RegisterInstanceContext(ctx, inst)
}

// Deregister 从 NNS 注册中心注销 Kitex 服务实例。
// 与 Register 对称：保留 tags、走 defaultWeight 与服务名兜底，
// 依赖 metadata/权重匹配的注册中心才能正确注销。
// server.Stop 关停路径的预算（#212 → #216）委托
// [nnsreg.RegisterCore.DeregisterInstance]：注册中心不可达时最多阻塞
// deregisterTimeout，不再拖死关停序列。需要取消/超时控制的场景用
// [Registry.DeregisterContext]。
func (r *Registry) Deregister(info *kregistry.Info) error {
	inst, err := r.buildInstance(info)
	if err != nil {
		return err
	}
	return r.core.DeregisterInstance(context.Background(), inst)
}

// DeregisterContext 与 [Registry.Deregister] 同语义，但显式传入 ctx
// （可取消/超时）。ctx 完全由调用方管理（直调透传，不叠加预算），
// 走单源 [nnsreg.RegisterCore.DeregisterInstanceContext]。
func (r *Registry) DeregisterContext(ctx context.Context, info *kregistry.Info) error {
	inst, err := r.buildInstance(info)
	if err != nil {
		return err
	}
	return r.core.DeregisterInstanceContext(ctx, inst)
}

// buildInstance 把 Kitex Info 转为 ereg.Instance：框架参数校验（info==nil
// 拒绝，历史文案保留）留在薄壳；转换委托单源 RegisterCore.BuildInstance。
func (r *Registry) buildInstance(info *kregistry.Info) (ereg.Instance, error) {
	if info == nil {
		return ereg.Instance{}, ekiterr.New("nns-kitex registry: info is nil")
	}
	return r.core.BuildInstance(info.ServiceName, info.Addr, info.Weight, info.Tags)
}
