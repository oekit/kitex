package kitex

import (
	"context"
	"time"

	kregistry "github.com/cloudwego/kitex/pkg/registry"
	nnsreg "github.com/oekit/nns/registry"
	ekiterr "github.com/oekit/pkg/errors"
	"github.com/oekit/registry"
	"github.com/oekit/registry/sdbridge"
)

// Register/Deregister 的缺省单次预算：kitex 的 kregistry.Registry 接口无
// ctx，框架在 server.Start 后自动 Register、server.Stop 时 Deregister——
// 不设预算则底层 Registrar（如 nacosimpl 经 invokeWithCtx 竞速）拿到的 ctx
// 永无截止时间，注册中心不可达时（反）注册退化为 SDK 内部阻塞时长，拖住
// 整个优雅关停序列。缺省 3s（#191 口径），住单源
// [nnsreg.RegisterCore] 构造内置（sdbridge.DefaultRegisterBudget，#216），
// 应显著小于 bootstrap 关停 closer 的预算（defaultTimeout），给错误处理与
// 后续 closer 留出余量。

// kitexRegistry 将 ekit [registry.Registrar] 适配为 Kitex [registry.Registry]。
//
// 薄壳化（治理审计 Lane-3 中#4，nns#296「nns registry 下沉」的直连形态
// 续篇）：配置面（权重/服务名兜底、单次预算）与执行骨架（预算化 (反)注册，
// 内部 sdbridge.RegisterWithBudget/DeregisterWithBudget）已收口单源
// [nnsreg.RegisterCore]（github.com/oekit/nns/registry，与 hertz/registry、
// hertz/nns、kitex/nns 四薄壳同源）；本类型只保留 Kitex 特化面——
// kregistry.Registry 接口满足、kregistry.Info 转换与错误包装（前缀留领域皮）。
//
// 与 kitex/nns（经 ServiceClient 注册，支持 mock 模式）不同，本 adapter
// 直连 registrar：registrar 构造期固定且非 nil，无 mock/降级门控（裁决：
// mock 是 ServiceClient 生命周期属性，直连形态不补——注册失败就该显式报错，
// 见 [nnsreg.RegisterCore] mock 裁决段）。
type kitexRegistry struct {
	core *nnsreg.RegisterCore
}

var _ kregistry.Registry = (*kitexRegistry)(nil)

// 零 breaking 契约（Lane-3 中#4）：选项构造与构造签名逐字钉住——单源替换
// 若破坏任一形态（签名/类型/返回类型），此处编译期即失败。
var (
	_ func(int) RegistryOption           = WithDefaultWeight
	_ func(string) RegistryOption        = WithDefaultServiceName
	_ func(time.Duration) RegistryOption = WithRegisterTimeout
	_ func(time.Duration) RegistryOption = WithDeregisterTimeout
)

var _ func(registry.Registrar, ...RegistryOption) kregistry.Registry = NewRegistry

// RegistryOption 是 [NewRegistry] 的配置选项函数类型；薄壳化后即为
// [nnsreg.RegisterOption] 的别名（单源选项集，hertz/registry、hertz/nns、
// kitex/nns 同一类型）——消费方 import 面与调用面零变化。
type RegistryOption = nnsreg.RegisterOption

// WithDefaultWeight 设置当 Kitex Info.Weight 为 0 时使用的默认权重。
// 默认值 10（与 Kitex [discovery.DefaultWeight] 一致，亦即
// [registry.DefaultInstanceWeight] 单源值）。语义单源见 [nnsreg.WithDefaultWeight]。
func WithDefaultWeight(w int) RegistryOption {
	return nnsreg.WithDefaultWeight(w)
}

// WithDefaultServiceName 设置当 Kitex Info.ServiceName 为空时使用的兜底服务名。
//
// Kitex 填进 registry.Info.ServiceName 的值与 ServiceInfo.ServiceName 不同源，
// 实测会是空串（#93）；不兜底则 sdbridge.ToInstance → registry.InfoFrom 硬报
// "registry: service name is empty"，注册失败导致服务端进程起来就退出。
// 不设置且 Info.ServiceName 为空时保持 fail-closed（原报错语义不变）。
// 语义单源见 [nnsreg.WithDefaultServiceName]。
func WithDefaultServiceName(name string) RegistryOption {
	return nnsreg.WithDefaultServiceName(name)
}

// WithRegisterTimeout 设置 Register 的单次预算（#191）。缺省 3s
// （RegisterCore 构造内置 sdbridge.DefaultRegisterBudget）。d <= 0 构造期
// panic（fail-fast：预算是防拖死关停序列的护栏），panic 文案保留历史领域
// 前缀（"kitex registry: ..."，经 [nnsreg.WithErrorPrefix] 注入拼装）。
// 语义单源见 [nnsreg.WithRegisterTimeout]。
func WithRegisterTimeout(d time.Duration) RegistryOption {
	return nnsreg.WithRegisterTimeout(d)
}

// WithDeregisterTimeout 设置 Deregister 的单次预算（#191）。语义与约束同
// [WithRegisterTimeout]；本预算应小于 bootstrap 给关停 closer 的超时。
// 语义单源见 [nnsreg.WithDeregisterTimeout]。
func WithDeregisterTimeout(d time.Duration) RegistryOption {
	return nnsreg.WithDeregisterTimeout(d)
}

// NewRegistry 将 ekit [registry.Registrar] 适配为 Kitex [registry.Registry]。
//
// 返回的 Registry 可直接传给 Kitex Server 的 [server.WithRegistry] 选项。
// Kitex 在 server.Start 后约 1 秒自动调用 Register，server.Stop 时调用
// Deregister——两者的单次预算缺省 3s（#191 口径），经 WithRegisterTimeout /
// WithDeregisterTimeout 覆盖；预算应小于 bootstrap 给关停 closer 的超时，
// 否则注册中心不可达时反注册会把关停序列拖满。
//
// reg 为 nil 时构造期 panic fail-fast（hertz#219 孪生口径，单源
// [sdbridge.EnsureNotNil]，#216）——配置错误启动即暴露，避免拖到框架内部
// goroutine 才炸出「未知来源 panic」。
//
// 薄壳化后经 [nnsreg.NewRegisterCore] 直连形态构造核心，并前置注入领域
// 错误前缀（"kitex registry: "，先于用户选项执行 → 预算选项 panic 文案
// 确定性），历史 panic/错误文案逐字保留。
func NewRegistry(reg registry.Registrar, opts ...RegistryOption) kregistry.Registry {
	sdbridge.EnsureNotNil(reg, "kitex: NewRegistry", "registrar")
	return &kitexRegistry{core: nnsreg.NewRegisterCore(reg,
		append([]nnsreg.RegisterOption{nnsreg.WithErrorPrefix("kitex registry: ")}, opts...)...)}
}

// Register 将 Kitex 服务实例注册到 ekit 注册中心。
//
// 框架参数校验与 Info 转换（[kitexRegistry.toInstance]，weight/服务名兜底）
// 留领域皮；单次预算（#191 → #216 单源收口）经
// [nnsreg.RegisterCore.RegisterInstance]（内部 sdbridge.RegisterWithBudget）：
// 接口无 ctx，单源内部补 Background + 预算，底层 Registrar 的取消/超时
// 语义自此生效；错误包装与文案不变（前缀留领域皮）。
func (r *kitexRegistry) Register(info *kregistry.Info) error {
	inst, err := r.toInstance(info)
	if err != nil {
		return ekiterr.Wrapf(err, "kitex registry: register")
	}
	if err := r.core.RegisterInstance(context.Background(), inst); err != nil {
		return ekiterr.Wrapf(err, "kitex registry: register %s", inst.Service)
	}
	return nil
}

// Deregister 从 ekit 注册中心注销 Kitex 服务实例。
//
// 转换与门控对称 [kitexRegistry.Register]；单次预算（#191 → #216）经
// [nnsreg.RegisterCore.DeregisterInstance]（内部 sdbridge.DeregisterWithBudget）：
// server.Stop 关停路径的 Deregister 不再有无限预算，注册中心不可达时
// 最多阻塞 deregisterTimeout，不再拖死关停序列。
func (r *kitexRegistry) Deregister(info *kregistry.Info) error {
	inst, err := r.toInstance(info)
	if err != nil {
		return ekiterr.Wrapf(err, "kitex registry: deregister")
	}
	if err := r.core.DeregisterInstance(context.Background(), inst); err != nil {
		return ekiterr.Wrapf(err, "kitex registry: deregister %s", inst.Service)
	}
	return nil
}

// toInstance 将 Kitex registry.Info 转换为 ekit registry.Instance
// （weight <= 0 时使用 defaultWeight 兜底，委托 [sdbridge.ToInstance]；
// ServiceName 为空时使用 defaultServiceName 兜底，#93）。框架 Info 转换留
// 领域皮（Lane-3 中#4 薄壳裁决）；defaultWeight/defaultServiceName 经
// [nnsreg.RegisterCore] 访问器读单源配置面，不再自持字段副本分叉。
func (r *kitexRegistry) toInstance(info *kregistry.Info) (registry.Instance, error) {
	if info == nil {
		return registry.Instance{}, ekiterr.New("info is nil")
	}
	name := info.ServiceName
	if name == "" {
		name = r.core.DefaultServiceName()
	}
	return sdbridge.ToInstance(name, info.Addr, info.Weight, r.core.DefaultWeight(), info.Tags)
}
