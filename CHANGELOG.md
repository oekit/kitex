# Changelog — oekit/kitex

## [observability/tracing/instrumentation/kitexotel/v0.7.22] — 2027-01-02

- 父模块地板随 kitex v0.18.0 同 train 升版（v0.17.0 → v0.18.0，四处路径拍平跟随根模块）；无 API 变更

## [v0.18.0] — 2027-01-02

- BREAKING：`registry/kitex` → `registry`、`nns/kitex` → `nns` 路径拍平（import 路径变更、导出符号与签名零变化；消费方别名 registrykitex / nnskitex 不变，仅换 import 路径）；包名对齐 hertz 孪生（package registry / nns），SPI import 统一 `ereg` 别名（kregistry 专指 cloudwego/kitex/pkg/registry）。理由：kitex/registry/kitex 是全矩阵唯一带框架叶子的适配包，其 ~140 行逐字孪生 hertz/registry 为平铺形态（#570）
- BREAKING：`cmd/thrift2openapi` → `thrift2openapi` 路径拍平（go install 行变更，package main 内容零变化）——cmd/ 是全 org 唯一的 cmd 目录、单子项，本仓其余根包全部单层、清单里也是唯一带 cmd/ 前缀的包条目，与 registry/kitex 同病多一层零信息（#570）
- BREAKING：`observability/metrics/instrumentation/kitexprom` → `kitexprom` 路径拍平（import 路径变更，package kitexprom 签名零变化）——根包里唯一 4 层深路径，hertz 孪生 hertzotel / hertztracer 全单层；kitexotel 因嵌套模块路径被 module 身份钉死不参与（#570）
- api-lifecycle / api-compat 承诺自 v0.18.0 起算（import / go install 路径 breaking，kitexmeta v0.6.0 迁移先例同口径）（#570）

## [istio/v0.7.3] — 2027-01-01

- 父模块地板随 kitex v0.17.0 同 train 升版（kitexotel：v0.14.1 → v0.17.0）与上游 cloudwego/kitex v0.16.4 → v0.17.0（istio 仅此一项）；kitexotel 另随根 tidy 对齐 bytedance/gopkg v0.2.0、cloudwego/gopkg v0.3.0（#547，replace 耦合）与矩阵依赖地板（concurrency v0.55.8、logx v0.20.2、pkg v0.94.4、tracing v0.11.2）；无 API 变更

## [observability/tracing/instrumentation/kitexotel/v0.7.21] — 2027-01-01

- 父模块地板随 kitex v0.17.0 同 train 升版（kitexotel：v0.14.1 → v0.17.0）与上游 cloudwego/kitex v0.16.4 → v0.17.0（istio 仅此一项）；kitexotel 另随根 tidy 对齐 bytedance/gopkg v0.2.0、cloudwego/gopkg v0.3.0（#547，replace 耦合）与矩阵依赖地板（concurrency v0.55.8、logx v0.20.2、pkg v0.94.4、tracing v0.11.2）；无 API 变更

## [nacosgov/v0.2.8] — 2027-01-01

- NewGovernanceConfig 守卫同拒 typed-nil 客户端——(*config_client.ConfigClient)(nil) 此前构造成功、首个治理订阅点才 panic（#544）；该修复仅随根 v0.15.3 发版、嵌套 tag 漏发，本版补发；上游 cloudwego/kitex v0.16.4 → v0.17.0、bytedance/gopkg v0.1.4 → v0.2.0（#546 #549）；矩阵依赖地板对齐（concurrency v0.55.8、core v0.25.6、logx v0.20.2、metrics v0.8.4、pkg v0.94.4、registry v0.12.4、registry/nacos v0.4.3）

关联问题单：kitex#544。

## [v0.17.0] — 2027-01-01

- BREAKING：`cmd/thrift2openapi` 并回根模块——删除嵌套 go.mod（合并零新依赖模块：thriftgo / yaml.v3 已在根 require 图内）；import 路径不变，下游把 require 从 `github.com/oekit/kitex/cmd/thrift2openapi` 改为 `github.com/oekit/kitex` 即可，原嵌套 tag `cmd/thrift2openapi/v0.1.x` 保留可解析；包由根清单登记为 Experimental（#557）
- 上游依赖升级：cloudwego/kitex v0.16.4 → v0.17.0、cloudwego/gopkg v0.2.1 → v0.3.0、bytedance/gopkg v0.1.4 → v0.2.0（#547）；kitexotel go.sum 随根 tidy 对齐（replace 耦合）

## [v0.16.0] — 2027-01-01

- 新增根包 `rpcx`（Experimental）：Kitex 客户端通用构造约定（NNS 服务发现优先/静态回退、RPC 与连接超时、方法级指标、可选观测性 suite 注入 `WithSuite`、可选 trace_id TTHeader 持久 metainfo 透传），自 Fuxi `pkg/rpcx` 下沉（#554）。观测性 suite 由调用方注入而非内置——内置须 import kitexotel 即须做嵌套模块（红线：obs-opentelemetry 抬 apache/thrift），为一行代码付独立 go.mod / tag 线 / dependabot / 清单登记的持续税不值；注入后根模块依赖面零变化（仅 otel/trace 由 indirect 转 direct）。`NewOptions` 在选项全部应用之后校验：显式非正 RPC/建连超时判错（构造期 fail-fast），位置参数非正回退默认；建连超时可经 `WithConnectTimeout` 覆盖。trace 透传的 OTel span → trace_id 解析委托 `traceid.SpanTraceFromContext`（判据 HasTraceID：透传只需 TraceID）；client 侧注入复用 kitexmeta 的 extractor 机器，自带 TTHeader 传输与 metainfo handler，不依赖 suite 是否注入。
- nns/kitex：补 `NewResolver` 权重归一化边界用例（Weight<=0 含正小数截断为 0 回退默认、重复实例去重、不改写 provider 输入；自 Fuxi pkg/rpcx 迁入，#554）。
- AGENTS：红线段补「只想用 kitexotel 一个 suite 的包走注入、不立嵌套模块」先例；「本仓包含」清单补 dualcontract / internal/e2e / rpcx，嵌套模块清单补 nacosgov。

关联问题单：kitex#554。

由 ekit v0.34.0（git.enjoye.top/enjoydream/ekit，冻结维护）拆分而来。所有 notable 变更记录如下。

## [v0.15.3] — 2026-12-30

- nacosgov NewGovernanceConfig 守卫同拒 typed-nil 客户端（#544）

关联问题单：kitex#544。

## [nacosgov/v0.2.7] — 2026-12-28

- nacosgov：ClientSuite/ServerSuite Options() 返回 opts 切片快照，避免外部改写内部状态（#535）

关联问题单：kitex#535。

## [v0.15.2] — 2026-12-28

- nacosgov：ClientSuite/ServerSuite Options() 返回 opts 切片快照，避免外部改写内部状态（#535）

关联问题单：kitex#535。

## [nacosgov/v0.2.6] — 2026-12-28

- docs: 修正 nacosgov 套件示例限定符与 nns/kitex 构造器示例（#527）

关联问题单：kitex#527。

## [v0.15.1] — 2026-12-28

- docs: 修正 nacosgov 套件示例限定符与 nns/kitex 构造器示例（#527）

关联问题单：kitex#527。

## [v0.15.0] — 2026-12-27

- 新增 BizErrorAwareErrorType 与 NewBizErrorAwareCBSuite：仅忽略类型化业务错误，链路错误照常计入熔断，并带构造期告警（#522）

关联问题单：kitex#522。

## [cmd/thrift2openapi/v0.1.2] — 2026-12-26

- 修复 kitex 嵌套模块 istio 的 InitXDS sync.Once 钉死首调错误（#514）与 cmd/thrift2openapi 的 bool/enum 默认值、模板变量校验、extends 路由、required 重复（#510–#513）；补发此前漏发的嵌套 tag（#519）

关联问题单：kitex#519。

## [istio/v0.7.2] — 2026-12-26

- 修复 kitex 嵌套模块 istio 的 InitXDS sync.Once 钉死首调错误（#514）与 cmd/thrift2openapi 的 bool/enum 默认值、模板变量校验、extends 路由、required 重复（#510–#513）；补发此前漏发的嵌套 tag（#519）

关联问题单：kitex#519。

## [v0.14.2] — 2026-12-26

- 修复 dualcontract 匿名 struct 形状漂移漏报；thrift2openapi 支持 bool/enum 默认值、路径模板反向校验、service extends 跨 include 路由继承与 required 去重；istio.InitXDS 首次失败后可重试恢复（#508 #509 #510 #511 #512 #513 #514）

关联问题单：kitex#508、kitex#509、kitex#510、kitex#511、kitex#512、kitex#513、kitex#514。

## [observability/tracing/instrumentation/kitexotel/v0.7.20] — 2026-12-25

- build(kitexotel): 父模块地板随 kitex v0.14.1 同 train 升版（audit 2026-12-25：嵌套 go.mod 地板 v0.14.0 → v0.14.1；零 API 变化，patch 段）

## [v0.14.1] — 2026-12-25

- - fix(kitexmeta): metainfo 透传缺省传输统一 TTHeaderFramed——此前 TTHeader-only 与本仓规范组合（WithBizErrorBridge/chainmw 口径）混用，同进程两种 thrift 传输组合放大解码层排查成本；服务端解码两侧均支持（flag sniff），对端非 kitex/旧版本按 #503 灰度说明回归；显式 WithTransportProtocol 可覆盖缺省

关联问题单：kitex#503。

## [nacosgov/v0.2.5] — 2026-12-24

- feat(nacosgov): degradation 类别——Nacos 配置驱动 client.WithFallback 热更（#495）

关联问题单：kitex#495。

## [v0.14.0] — 2026-12-24

- - feat(istio): 聚合 xDS Suite 桥接——NewXDSClientSuite（xDS 路由 RDS + EDS 服务发现 + 动态熔断 + 重试策略一次接入）与 NewXDSServerOption（istiod 服务端限流热更，走 kitex limit.Option.UpdateControl）；旧熔断单面 NewXDSClientOption 保留并标注适用边界，godoc 钉住与 nacosgov 的 mesh/非 mesh 互斥
- chore(observability/kitexotel): NewClientOptions/NewServerOptions/NewTracingClientOptions 标 Deprecated 指向 NewClientTracingSuite/NewServerTracingSuite（手写 OTel 传播链与上游 suite 桥接语义重复、覆盖面更窄、零调用方，兼容保留）
- docs: AGENTS.md 版本行 v0.13.0→v0.16.4；nacosgov 类别清单删去从未实现的 degradation（kitex client.WithFallback 落地面另开 issue 追踪 #495）

## [nacosgov/v0.2.4] — 2026-12-23

- fix(nacosgov): GovernanceConfig.closed 改 atomic.Bool，Close 用 CompareAndSwap 幂等并支持重订阅复位（code_pattern R1 收口）

## [nacosgov/v0.2.3] — 2026-12-23

- fix(nacosgov): GovernanceConfig Close 改锁+closed 状态幂等，支持 subscribe 复用后二次 Close；limiter 锁内下发防旧值覆盖

## [v0.13.0] — 2026-12-22

- BREAKING(chainmw): ToKitex/ServerContext 返回 endpoint.Middleware 并使用 endpoint.Endpoint（修复文档示例无法通过类型检查；删除未导出别名类型）
BREAKING(registry/kitex): 删除不可用的导出 ResolverOption 与 NewResolver 的 opts 参数（无导出选项构造器，parity 与 hertz resolver 对齐）
chore(deps): 适配 core GetPodIP 错误传播 + 地板波（pkg v0.86.0 / logx v0.17.0 / core v0.24.0 / concurrency v0.53.0 / metrics v0.6.0 / nns v0.16.0 / registry v0.12.0 / tracing v0.9.0）

## [v0.12.1] — 2026-12-20

- fix: WithGovernanceRetryBackoff 显式非法值构造期 fail-fast（此前静默回退 500ms/30s，Option 记账 NewGovernanceConfig 统一上抛）；WithStopWatchdogBudget 三态建模（0=缺省 10s/负=显式禁用/正=自定义，对齐 hertz WithReadyProbeTimeout）（kitex#471）

关联问题单：kitex#471。

## [v0.12.0] — 2026-12-19

- feat(kitexmeta): 通用 metainfo 读写助手（#461）——新增 WithPersistentMeta/WithTransientMeta/PersistentMeta/Meta 薄封装（委托 bytedance/gopkg/cloud/metainfo，单一真相源不变），godoc 写明键全链路大小写敏感与空键/空值写入 no-op 契约；下游可去除 gopkg 直连 import（#462）

关联问题单：kitex#461。

## [v0.11.3] — 2026-12-10

- feat(api-lifecycle): 根模块与 3 个库嵌套模块接入 API 生命周期清单与门禁（14 包/4 册，--check-compat-doc）（#435）; docs: kitexmeta 契约入 README、嵌套锁步表述修正（#434）; build(deps): all-deps 组更新收编（#436）; ci(security): 启用 CodeQL 定时扫描（oekit/oekit#388）

## [observability/tracing/instrumentation/kitexotel/v0.7.19] — 2026-12-10

- feat(api-lifecycle): 根模块与 3 个库嵌套模块接入 API 生命周期清单与门禁（14 包/4 册，--check-compat-doc）（#435）; docs: kitexmeta 契约入 README、嵌套锁步表述修正（#434）; build(deps): all-deps 组更新收编（#436）; ci(security): 启用 CodeQL 定时扫描（oekit/oekit#388）

## [nacosgov/v0.2.2] — 2026-12-10

- feat(api-lifecycle): 根模块与 3 个库嵌套模块接入 API 生命周期清单与门禁（14 包/4 册，--check-compat-doc）（#435）; docs: kitexmeta 契约入 README、嵌套锁步表述修正（#434）; build(deps): all-deps 组更新收编（#436）; ci(security): 启用 CodeQL 定时扫描（oekit/oekit#388）

## [istio/v0.7.1] — 2026-12-10

- feat(api-lifecycle): 根模块与 3 个库嵌套模块接入 API 生命周期清单与门禁（14 包/4 册，--check-compat-doc）（#435）; docs: kitexmeta 契约入 README、嵌套锁步表述修正（#434）; build(deps): all-deps 组更新收编（#436）; ci(security): 启用 CodeQL 定时扫描（oekit/oekit#388）

## [observability/tracing/instrumentation/kitexotel/v0.7.18] — 2026-12-08

- build(kitexotel): 父模块地板对齐 kitex v0.11.2

## [v0.11.2] — 2026-12-08

- fix(kitexmeta): 自定义 extractor 空键/空值注入补一次性 Warn 与键大小写敏感契约入文档（#425）

## [nacosgov/v0.2.1] — 2026-12-05

- feat(nacosgov): RunWithGovernance 生命周期接线——治理族 Close 够得着关停序列（第七轮审计 Lane-3#5，#399）；此前 App.Close 不经过 nacosgov 治理面，Watch/句柄只在进程退出时被动回收。

## [cmd/thrift2openapi/v0.1.1] — 2026-12-05

- feat(thrift2openapi): -envelope-fields 包络定制 / -error-responses 错误响应模板 / -extra-routes 补录表（#281、#288）；布尔注解 bare 形态按存在即真兜底（#223）；fmt.Errorf→errors 三形态对位替换（#520 波）。纯 CLI 工具（package main），无库消费面。

## [v0.11.1] — 2026-12-04

- refactor(registry): 直连孪生薄壳化——RegisterCore 下探收敛 nns 单源（#397，第七轮审计 Lane3 中#4；执行面 -15 行/仓、选项零 breaking）+ nacosgov.RunWithGovernance 生命周期接线（#399）+ kitexprom asRegistry 构造期 fail-fast + dependabot 补登 nacosgov（#396）；随车 bootstrap 地板 v0.9.1

## [nacosgov/v0.2.0] — 2026-12-02

- refactor(nacosgov)!: ClientSuite.Close 收敛 Close(ctx) 契约（kitex#390，2026-12-01 审计 R1 生命周期签名违规；BREAKING——调用方 suite.Close() → suite.Close(ctx)，编译期暴露；ctx 语义：OrBackground 兜底 + 取消预检，内部 closer 链同步内存面不下传）+ 补齐本版版本节——上一个已发布 tag（nacosgov/v0.1.0）的 CHANGELOG 快照缺本版段（tag 快照不可变，#234 门禁勘误），本版补上（Nacos 治理族整仓下沉嵌套模块首发随 kitex#376/#387）；依赖地板随 align 追平 pkg v0.68.2 + registry/nacos v0.3.2；.github/dependabot.yml 补 /nacosgov 登记（并修复 kitexotel 条目被 YAML 重复键静默覆盖的真 bug——kitexotel 此前从未被登记）

## [v0.11.0] — 2026-12-02

- **BREAKING**（refactor）：Nacos 治理族整仓下沉嵌套模块 `github.com/oekit/kitex/nacosgov`（2026-12-01 审计 R3 架构面，kitex#376，kitex#387；nacosgov/v0.1.0 同 train）——GovernanceConfig/NewGovernanceConfig/NewClientSuite/NewServerSuite/SubscriptionState/WithGovernanceRetryBackoff 等全族 import 路径 `github.com/oekit/kitex` → `github.com/oekit/kitex/nacosgov`（导出符号与签名零改动，机械改 import 即完成迁移）。动机：治理族是根模块唯一的 nacos-sdk 依赖面，全矩阵零外部生产消费方（grep 核实）——下沉后根 go.mod 摘 nacos-sdk-go/v2 + registry/nacos + registry/nacosimpl + nns/nacos（-40 行 require，nacos 全家桶 29 个 alibaba/aliyun 传递依赖全清），`go list -deps .` nacos 零命中。nns/kitex facade 集成测试改走 nns 根包 mock 门面（同一入口零三方依赖）。** BREAKING 迁移：`import "github.com/oekit/kitex"` → `import "github.com/oekit/kitex/nacosgov"`（其余不变）

## [v0.10.6] — 2026-12-01

- fix(governance): ConfigSource 显式 FirstReadAttempts=1——nacos v0.3.1 传输层首读重试与治理层重试解耦（registry#316 消费方适配，kitex#385）：nacos v0.3.1 默认首读重试（3 次/2s 退避）会把瞬时 GetConfig 失败吸收在传输层，订阅状态机 Attempts 计数/降级面失真（CI TestSubscriptionStates 二连红实锤）；kitex 自持 WithGovernanceRetryBackoff + Attempts 计数是重试策略唯一权威，nacos 层改单次转发；三处 NewConfigSource 构造统一经 firstReadBootstrap 助手。registry/nacos 地板随迁 v0.3.1

## [v0.10.5] — 2026-12-01

- refactor(bootstrap): RunServer 编排收编 bootstrap.RunServerCore 单源（服务族审计条目 1，oekit/bootstrap#334，kitex#375）——GoBackground/recover→关机/禁用探活同步回调/探活三分叉/超时归一编排 ~55 行平行退役（本仓净 -29 行）；领域皮（端口归属预检 #38/RegisterStartHook 就绪门 #120/#137/Stop 看门狗 #299 经 BeforeProbe/ExitBackground 缝接线）原样留仓；公开 Option 面签名零变化。bootstrap 地板随迁 v0.9.0
- chore: 地板随迁（registry v0.11.1/nacos v0.3.0/kitexotel v0.10.5 嵌套面）（tag 快照 CHANGELOG 回填：本版段在打 tag 时漏写，按 matrix-tools #151 先例补记——tag 快照不可动，本段落 main 供审计核验）。

## [v0.10.4] — 2026-11-30

- refactor(nns): registry 胶水薄壳化——配置面/兜底链/预算化(反)注册下沉单源 github.com/oekit/nns/registry（治理审计「nns registry 下沉」，oekit#262 台账项，nns#296 随 v0.13.0 首发）——WithDefaultWeight/WithDefaultServiceName/WithRegisterTimeout/WithDeregisterTimeout 四选项与 resolveServiceName 三级兜底链、mock 门控、预算化 (反)注册骨架全部下沉；本仓 nns/kitex/registry.go 保留 Kitex 特化薄壳（kregistry.Registry 接口满足、*kregistry.Info 转换）。行为面：错误/panic 前缀统一为 "nns registry: ..."（原 "nns-kitex registry: "，调用方不应解析文案）；mock 门控、三级兜底、3s 缺省预算、权重 10 缺省逐字保持。公开签名不变（NewRegistry 仍返回 kregistry.Registry），零迁移成本。同波 nns 地板 v0.12.0→v0.13.0 + 新增 nns/nacos v0.1.0（facade_integration_test.go 的 nnsnacos.New 消费面，nns#289）。关联问题单：oekit#262。

## [v0.10.3] — 2026-11-30

- - refactor: 治理订阅退避 backoffLocked 接 retry.SaturatedBackoff——手抄 d*=2 补 #283 溢出饱和护栏（kitex#364，etcdx#204 同款收敛漏网收编）；defaulting 保留本侧，语义边界测试钉住（kitex#366 载体）。

## [v0.10.2] — 2026-11-29

- chore(test): 测试断言换 stdlib——摘除对 cloudwego/hertz 的 test-only 依赖（#349）——RPC 仓为测试断言助手背 HTTP 框架模块图；7 处 assert.Nil/DeepEqual/NotNil 改 t.Fatal/t.Fatalf，go.mod 零 cloudwego。

关联问题单：kitex#349。

## [v0.10.1] — 2026-11-23

- build: 依赖地板对齐（矩阵地板波次）——新地板：github.com/oekit/pkg v0.59.0 。零行为变化；已发布产物的 go.mod 地板此前滞后于矩阵登记版本，本版把新地板焊进已发布产物。

## [v0.10.0] — 2026-11-21

- 消费方后处理收编面（#281/#288，octopus 两段管线实证）：

- feat: thrift2openapi 新增 -envelope-fields 包络字段定制（有序；data 承载业务载荷，其余按名取类型；缺省形态输出逐字不变）——消费方 msg→message 改名 + trace_id 追加不再靠后处理（#281）
- feat: thrift2openapi 新增 -error-responses 统一错误响应模板（code=描述）；api.noauth/-auth-exempt 路由跳过 401；IDL 显式同码响应不覆盖（#281）
- feat: thrift2openapi 新增 -extra-routes 结构化补录表（YAML/JSON）——IDL 外手写路由进文档；plain（text/plain 非包络）/data（包络内联 schema）两形态；security 三态；豁免删除后应用允许覆盖；非法条目构造期报错（#288）

关联问题单：kitex#281、kitex#288。

## [v0.9.0] — 2026-11-21

- 第三轮设计/缺陷审计（2026-11-21）kitex 修复：

- fix: 两处 NewResolver 补 nil fail-fast（接口走 EnsureNotNil、具体指针 c==nil）——lbcache 刷新 goroutine 裸 panic 堵死（#315）
- feat: chainmw.ToKitex 自动注入 transport 上下文（operation 从 rpcinfo 推导、kind 区分 grpc/thrift），ServerContext 变可选覆盖——AccessLog SkipPaths/Redact 不再因漏挂 ServerContext 失效（#315）
- fix: transportx ReplyHeader 改用 metainfo.SendBackwardValue 真正回传——MetadataPropagate 在 kitex 上不再恒 no-op（#315）
- feat: WithBizErrorBridge 组合 AllErrorRetry 运行期告警一次 + godoc 明确禁止（#315）
- feat: 治理订阅可观测+自愈——SubscriptionStates/Degraded + 指数退避后台重试（WithGovernanceRetryBackoff）；NewClientSuite/NewServerSuite 在 gov==nil 且显式启用策略时构造期 fail-fast——Nacos 抖动不再让治理层静默裸奔且永不恢复（#315）

关联问题单：kitex#315。

## [observability/tracing/instrumentation/kitexotel/v0.7.17] — 2026-11-20

- fix(bridge): DetailedError 兜底 Message 脱敏——de.Error() 全文改固定短文案 rpc error，原文留 Cause 链经 Fail 落日志（#298）
fix(bootstrap): RunServer closer 加 Stop 看门狗，超关停预算未返回打 Warn（#299）
fix(bridge): FromKitexError 加 overlimit 映射段（ErrOverlimit 哨兵族→50300/503）；探针实证 client 侧远端不可识别，canary 钉住前提（#300）
refactor(e2e): startEchoServer 收编 internal/e2e 导出；kitexotel 断言对齐正典类型化 1001（重复用例删除）；kitexprom 文档补 latency_us 单位说明（#301）

## [v0.8.7] — 2026-11-20

- fix(bridge): DetailedError 兜底 Message 脱敏——de.Error() 全文（传输层细节/远端错误链）改固定短文案 rpc error，原文留 Cause 链经 Fail 落日志；此前经 writeBizError 原样回显 HTTP 响应体，穿透 cause 不回显防泄漏教义（#298）
fix(bootstrap): RunServer closer 加 Stop 看门狗——超关停预算未返回打 Warn（预算取 ctx deadline→WithStopWatchdogBudget→缺省 10s）；此前 Stop 挂死时整条关停链无限期卡死且无信号（#299）
fix(bridge): FromKitexError 加 overlimit 映射段（ErrOverlimit 哨兵族→50300/503，对齐 shedding 口径）——限流拒绝此前被 DetailedError 兜底成 50000/500 内部错误；探针实证 client 侧远端不可识别（哨兵不随线上传输），canary 钉住前提（#300）
refactor(e2e): startEchoServer 收编 internal/e2e 导出（42 行×2 逐字副本消除，kitexotel 可 import）；kitexotel BizErrorBridge 断言对齐正典类型化 1001（滞留 bridge.go #94 已作废旧口径的重复用例删除）；kitexprom 文档补 latency_us 单位说明（#301）

## [v0.8.6] — 2026-11-19

- 第二轮重复逻辑深挖审计（2026-11-19）kitex 修复：

- fix: nns NewRegistry 的 nil fail-fast 改手写 c == nil 判定——sdbridge.EnsureNotNil 对具体类型指针恒 false（typed-nil 装箱进 any 后 dep == nil 不成立，hertz/nns 注释点名的坑），NewRegistry(nil) 此前静默放行、首次 Register 在框架注册 goroutine 里 nil deref；补 NewRegistry(nil) panic 回归；defaultWeight 裸 10 接 registry.DefaultInstanceWeight（#289）
- fix: WithOnReady 无探活目标路径不再 Run 前同步回调——改走 ReadyProbe 空 Target 路径等 RegisterStartHook 的 Started 门（listener 绑定成功进入 serving）后回调，消除「注册中心已有实例但端口未监听」窗口（对称 hertz #131 已收敛口径）；显式禁用（WithReadyProbeTimeout 负数）保留旧同步回调语义；补真 server 回归断言回调时端口已在监听（#290）

关联问题单：kitex#289、kitex#290。

## [v0.8.5] — 2026-11-18

- 两项单源消费:RunServer 探活骨架委托 core/lifecycle.ReadyProbe(core#208,#142 口径更新为单源引用);kitex/nns 两 adapter 接入 sdbridge 注册预算/权重兜底,NewRegistry 补 EnsureNotNil(hertz#219 孪生收口);行为与导出面不变,地板 core v0.17.0/registry v0.8.0/pkg v0.54.0

## [v0.8.4] — 2026-11-18

- build: 矩阵依赖地板对齐(pkg v0.53.0/metrics v0.4.2)

## [v0.8.3] — 2026-11-16

- refactor: fmt.Errorf → oekit/pkg/errors 三形态对位替换（#520 替换波）+ 依赖地板抬至 pkg v0.52.0。文案逐字节同形（测试断言零修改），多 %w/%w 居中/哨兵前置形态按仓规保留

## [v0.8.2] — 2026-11-14

- refactor: interface{} → any(1.18 别名,9 处)——panic 中间件/bridge/kitexmeta/熔断指标/kitexotel option/thrift2openapi,零行为差异可读性现代化

## [v0.8.1] — 2026-11-14

- refactor(dualcontract): sort.Slice → slices.SortFunc（cmp 单比较函数，sort.Interface 三件套退役）+ reflect 遍历 for 计数 → range over int（Go 1.22）——排序口径不变，行为等价现代化

## [v0.8.0] — 2026-11-13

- **BREAKING**：1) 删除 NewLogger（Deprecated 别名）——迁移 github.com/oekit/logx/kitexlog 的 kitexlog.NewLogger（行为一致）。2) 熔断指标面随 metrics v0.4.0 迁类型化入口（CircuitState 枚举/ObserveBreakerStateTyped/ObserveTransitionTyped）。地板抬 metrics v0.4.0 / pkg v0.48.0 / logx v0.11.0 / concurrency v0.36.0 / nns v0.9.0。

## [v0.7.19] — 2026-11-13

- 依赖地板对齐 pkg v0.47.0/concurrency v0.34.1。

## [v0.7.18] — 2026-11-11

- - build: 依赖地板对齐（floor sync，无代码变更）

## [v0.7.17] — 2026-11-10

- - build: 依赖地板对齐（第二轮发版后 floor sync，无代码变更）

## [observability/tracing/instrumentation/kitexotel/v0.7.16] — 2026-11-10

- - build: 嵌套自依赖对齐——kitex v0.7.16（floor sync，无代码变更）

## [observability/tracing/instrumentation/kitexotel/v0.7.15] — 2026-11-10

- - build: 依赖地板对齐（floor sync，无代码变更）

## [v0.7.16] — 2026-11-10

- - build: 依赖地板对齐（floor sync，无代码变更）

## [v0.7.15] — 2026-11-10

- - build: 依赖地板对齐（floor sync，无代码变更）

## [observability/tracing/instrumentation/kitexotel/v0.7.14] — 2026-11-08

- build: 依赖地板对齐——本版把 oekit 依赖地板抬到各依赖当前最新已发布版本（matrix-tools/scripts/align_floors.py 维护轮）

## [v0.7.14] — 2026-11-08

- build: 依赖地板对齐——本版把 oekit 依赖地板抬到各依赖当前最新已发布版本（matrix-tools/scripts/align_floors.py 维护轮）

## [v0.7.13] — 2026-11-08

- test(bootstrap): #137 复审收口——预检 TOCTOU 补全链路回归钉（预检通过 → 他人抢占端口 → 本进程 bind 失败 ⇒ runDone 门拦截，不回调 onReady、按启动失败关机）；修复本体已于 v0.7.12 随 #120 落地（RegisterStartHook 门 + 建连后 runDone 复核——kitex server.Server 无 IsRunning 自省 API，复核采用 started/runDone 双信号），#137 系按旧实现状态的重报，注释引用同步补挂
- docs(bootstrap): 预检/复核注释补挂 #137——「探活成功后复核 server 状态」的选型理由（无 IsRunning ⇒ 双信号复核）显式成文

关联问题单：kitex#137。

## [observability/tracing/instrumentation/kitexotel/v0.7.13] — 2026-11-07

- build: 父模块地板对齐（嵌套 go.mod 的父仓 require 跟随最新，audit 门禁项）

## [cmd/thrift2openapi/v0.1.0] — 2026-11-07

- 首发：thrift IDL（api.* 注解体系）→ OpenAPI 3.0 文档生成器——thriftgo 真 parser、api 注解全量、$ref 收敛、路由豁免、envelope/auth 标记，go install 即用（kitex#124）

关联问题单：kitex#124。

## [observability/tracing/instrumentation/kitexotel/v0.7.12] — 2026-11-07

- fix(bootstrap): 就绪探活改两阶段正向信号（RegisterStartHook 门 + 建连复核 runDone）——预检 TOCTOU 误判窗口闭合（#120）
- docs(bootstrap): 二次 Stop 注释按 kitex v0.16.4 实况修正——sync.Once 幂等、全仓无 ErrServerDone 符号（#121）
- feat(bridge): WithBizErrorMapper server 侧 error-mapper 钩子——AppError→BizStatusError 映射挂通用中间件出口单点生效（#122）
- feat(dualcontract): 新包——hz/kitex 双传输契约防漂移原语（ShapeOf/DiffShapes/AssertSameShape + 幂等键契约常量）（#123）
- feat(cmd/thrift2openapi): 新嵌套模块——thrift→OpenAPI 3 生成器（thriftgo 真 parser、api 注解全量、$ref 收敛、路由豁免、envelope/auth 标记），替换各服务手搓 regex 解析脚本（#124）
- fix(bootstrap): WithReadyProbeTimeout 语义与 hertz 统一——负数=禁用探活+Run 前同步回调、零值=默认 5s（oekit#142 kitex 侧）
- build: 依赖地板对齐（pkg v0.37.1 / logx v0.8.6 / bootstrap v0.6.15 等全线）

关联问题单：kitex#120、kitex#121、kitex#122、kitex#123、kitex#124。

## [v0.7.12] — 2026-11-07

- fix(bootstrap): 就绪探活改两阶段正向信号（RegisterStartHook 门 + 建连复核 runDone）——预检 TOCTOU 误判窗口闭合（#120）
- docs(bootstrap): 二次 Stop 注释按 kitex v0.16.4 实况修正——sync.Once 幂等、全仓无 ErrServerDone 符号（#121）
- feat(bridge): WithBizErrorMapper server 侧 error-mapper 钩子——AppError→BizStatusError 映射挂通用中间件出口单点生效（#122）
- feat(dualcontract): 新包——hz/kitex 双传输契约防漂移原语（ShapeOf/DiffShapes/AssertSameShape + 幂等键契约常量）（#123）
- feat(cmd/thrift2openapi): 新嵌套模块——thrift→OpenAPI 3 生成器（thriftgo 真 parser、api 注解全量、$ref 收敛、路由豁免、envelope/auth 标记），替换各服务手搓 regex 解析脚本（#124）
- fix(bootstrap): WithReadyProbeTimeout 语义与 hertz 统一——负数=禁用探活+Run 前同步回调、零值=默认 5s（oekit#142 kitex 侧）
- build: 依赖地板对齐（pkg v0.37.1 / logx v0.8.6 / bootstrap v0.6.15 等全线）

关联问题单：kitex#120、kitex#121、kitex#122、kitex#123、kitex#124。

## [observability/tracing/instrumentation/kitexotel/v0.7.11] — 2026-11-06

- build: 矩阵依赖地板对齐（第二轮发版后置·收敛圈）

## [v0.7.10] — 2026-11-06

- build: 矩阵依赖地板对齐（第二轮发版后置·收敛圈）

## [observability/tracing/instrumentation/kitexotel/v0.7.10] — 2026-11-06

- build: 矩阵依赖地板对齐（第二轮发版后置）

## [v0.7.9] — 2026-11-06

- build: 矩阵依赖地板对齐（第二轮发版后置）

## [observability/tracing/instrumentation/kitexotel/v0.7.9] — 2026-11-06

- build: 矩阵依赖地板对齐（第二轮发版后置）

## [v0.7.8] — 2026-11-06

- build: 矩阵依赖地板对齐（第二轮发版后置）

## [observability/tracing/instrumentation/kitexotel/v0.7.8] — 2026-11-06

- build: 矩阵依赖地板对齐（维护轮 #233）

## [v0.7.7] — 2026-11-06

- build: 矩阵依赖地板对齐（维护轮 #233）

## [v0.7.6] — 2026-11-03

- BizErrorBridge 链后收敛类型化 biz 错误，自动带 TTHeader 传输前提与双侧 meta handler，消灭 (nil,nil) 假成功（#94）
- Register/Deregister 空服务名兜底 WithDefaultServiceName，回退 Init 声明的自身服务名（#93）
- InstancesToKitex 发现侧 Weight<=0 回填默认权重 10（#92）

关联问题单：kitex#92、kitex#93、kitex#94。

## [observability/tracing/instrumentation/kitexotel/v0.7.7] — 2026-11-03

- build: 把 pkg v0.32.0 的地板带进已发布产物（v0.7.6 的快照嵌的是 pkg v0.31.2，消费方解析得到却拿到旧内容）（kitex#90）

关联问题单：kitex#90。

## [observability/tracing/instrumentation/kitexotel/v0.7.6] — 2026-11-03

- build: 把 pkg v0.31.2、logx v0.8.2 与 logx/kitexlog v0.1.8 的地板带进已发布产物（kitexotel v0.7.5 的快照嵌的是 pkg v0.31.1、logx v0.8.0，消费方拿不到新内容）（kitex#86）

关联问题单：kitex#86。

## [observability/tracing/instrumentation/kitexotel/v0.7.5] — 2026-11-02

- 抬嵌套模块地板 github.com/oekit/logx/kitexlog v0.1.4 → v0.1.6（oekit/oekit#104）

## [v0.7.5] — 2026-11-02

- 抬嵌套模块地板 github.com/oekit/logx/kitexlog v0.1.4 → v0.1.6（oekit/oekit#104）

## [observability/tracing/instrumentation/kitexotel/v0.7.4] — 2026-11-02

- build: 矩阵内依赖地板 `bootstrap` v0.6.6 → v0.6.7、`pkg` v0.31.0 → v0.31.1（维护轮全量对齐；本版不含 API 变更）

## [v0.7.4] — 2026-11-02

- build: 矩阵内依赖地板 `bootstrap` v0.6.6 → v0.6.7、`pkg` v0.31.0 → v0.31.1（维护轮全量对齐；本版不含 API 变更）

## [observability/tracing/instrumentation/kitexotel/v0.7.3] — 2026-11-01

- build: 矩阵内依赖地板 `nns` v0.5.4 → v0.5.5（维护轮全量对齐；本版不含 API 变更）

## [v0.7.3] — 2026-11-01

- build: 矩阵内依赖地板 `nns` v0.5.4 → v0.5.5（维护轮全量对齐；本版不含 API 变更）

## [observability/tracing/instrumentation/kitexotel/v0.7.2] — 2026-10-29

- build: 依赖地板对齐——concurrency 抬到 v0.23.2

## [v0.7.2] — 2026-10-29

- build: 依赖地板对齐——concurrency 抬到 v0.23.2

## [v0.7.1] — 2026-10-28

- fix(bootstrap): 就绪探活区分「关停打断」与「探活失败」——hertz #48 的同型修法下沉

kitex 侧的就绪探活**没有区分「探活失败（启动失败）」与「探活被正常关停打断」**：关机恰好落在探活窗口内时，探活返回的错误被记成 ERROR「kitex ready probe failed」并**再次 `app.RequestShutdown()`** ⇒ 值班看到 ERROR 会**误判为「服务启动失败」**并被错误告警，而实际是**正常终止**。hertz 侧已修过同型问题（#48），但**修法没有下沉到 kitex** ⇒ 两个适配器的运维语义漂移。

为什么难发现：错误信息里带着真实的 `err`（如「connection refused」），看起来完全像启动失败；且只在「关机恰好落在探活窗口内」这个窄窗口触发 ⇒ 复现困难、误报会被当成真故障处理。

把 hertz 的三件套对称搬过来：① 哨兵 `errProbeAborted`（旧实现返回的是**裸** `errors.New(...)` ⇒ 调用方拿不到可判别的错误，只能把所有错误一律当「探活失败」）；② **关停优先于超时**（`ctx.Err() != nil` 先判，避免关停落在探活窗口尾部时被报成 timeout）；③ 调用侧分流：`errors.Is(err, errProbeAborted)` 只记 Info 且**不**请求关机，其余错误仍按「探活失败 ⇒ 请求关机」处理（既有语义不变——探活超时仍是启动失败，否则真失败会被放过 ⇒ 服务假活）。

补 3 条用例（与 hertz 侧对称）：ctx 取消返回哨兵、探活超时仍是普通 error、关停与超时同时发生时关停优先（#48）

## [observability/tracing/instrumentation/kitexotel/v0.7.0] — 2026-10-24

- fix: 嵌套模块版本与根模块**锁步发布**（v0.1.0 → v0.7.0）——v0.1.0 撞上根模块**改名前**
  （旧模块路径，原文见 #44）的历史版本号，代理上那几版的 `.mod` 仍声明旧模块
  路径；Go 解析嵌套模块路径时按同一版本号探测父模块前缀候选，命中脏条目即**硬失败**
  （`module declares its path as ... but was required as ...`）⇒ 消费方首次 `go get`
  间歇性失败（#44）。改用与根模块同号的版本后，父模块前缀候选落在声明正确的版本上，
  无论代理缓存状态如何都能解析成功；附带收益：消费方 `go get` 不必猜该用哪个版本
- docs: 补依赖面澄清——`kitexotel` 自身依赖 `kitex-contrib/obs-opentelemetry v0.3.0`，
  后者仍把 `apache/thrift` 抬到 v0.16.0 ⇒ **用了 tracing suite 的下游 MVS 仍会选到
  thrift v0.16.0**，仍需自己的 `replace github.com/apache/thrift => github.com/apache/thrift v0.13.0`
  压住（v0.7.0 CHANGELOG 里「下游选到的 thrift 回到 v0.13.0」这句只对**不引嵌套模块**的
  下游成立）（#44）

## [istio/v0.7.0] — 2026-10-24

- fix: 嵌套模块版本与根模块**锁步发布**（v0.1.0 → v0.7.0）——与 `kitexotel` 同因：
  v0.1.0 撞上根模块改名前的历史版本号，消费方首次 `go get` 间歇性硬失败（#44）

## [observability/tracing/instrumentation/kitexotel/v0.1.0] — 2026-10-24

- **首版**：自 github.com/oekit/kitex 拆分为独立嵌套模块（随 kitex v0.7.0 同 train；首版无旧 API，无迁移面；行为与拆分前一致）。

## [istio/v0.1.0] — 2026-10-24

- **首版**：自 github.com/oekit/kitex 拆分为独立嵌套模块（随 kitex v0.7.0 同 train；首版无旧 API，无迁移面；行为与拆分前一致）。

## [v0.7.0] — 2026-10-24

- **BREAKING**: 根模块依赖面断开 apache/thrift v0.16.0——kitexotel 与 istio 拆成嵌套模块（import 路径不变），根包 NewServerTracingSuite / NewClientTracingSuite 迁至 kitexotel；下游选到的 thrift 回到 v0.13.0（#37）
- fix(bootstrap): 就绪探活与 `svr.Run()` 并发化（#38）——`WithReadyAddr` 不再必然超时致 server 从不启动

## [v0.6.6] — 2026-10-23

- docs: 补 v0.3.9 / v0.3.10 发布序回退的事实声明，并补齐 v0.3.9 缺失的版本节——当前请用主线版本 v0.6.5+（#33）

## [v0.6.5] — 2026-10-22

- build(deps): logx/kitexlog 地板 v0.1.1 → v0.1.4（父模块地板与 logx v0.7.1 对齐；零代码改动）

## [v0.6.4] — 2026-10-22

- build: 矩阵依赖地板对齐——logx v0.7.0 → v0.7.1、registry v0.4.1 → v0.5.0
  并改用嵌套模块 registry/nacos v0.1.0（registry v0.5.0 起 nacos 子包迁独立模块，
  根仓不再提供该子包）；零代码改动，测试随依赖切到嵌套模块

## [v0.6.3] — 2026-10-19

- build: 矩阵内依赖地板对齐（align_floors 不动点）：bootstrap v0.6.1 → v0.6.2、concurrency v0.5.4 → v0.17.0、core v0.7.0 → v0.9.2、logx v0.6.0 → v0.7.0、nns v0.4.1 → v0.4.2、pkg v0.11.0 → v0.15.1

## [v0.6.2] — 2026-10-18

- fix(deps): metrics v0.1.7 地板对齐（零代码改动）

## [v0.6.1] — 2026-10-18

- fix(deps): 全部 oekit 依赖地板对齐最新（bootstrap v0.6.1、nns v0.4.1、registry v0.4.1、logx v0.6.0、core v0.7.0，零代码改动）

## [v0.6.0] — 2026-10-17

### Breaking
- **主包提升至模块根**：`github.com/oekit/kitex/kitex` → `github.com/oekit/kitex`、
  `.../kitex/kitex/kitexmeta` → `.../kitex/kitexmeta`（仅移动目录与导入路径，零逻辑变化）

### Added（go-kratos 对齐）
- `transportx` 新子包：Kitex ctx → core/transport 适配（metainfo 后端；
  ctx 盒子指针承载原地写语义，写仅影响链内读取、线上透传需调用前构造 ctx）
- `chainmw` 新子包：core/chain 栈接入 kitex——`ToKitex`（resp/next 经 ctx 桥接，
  出参回填与错误语义与直连一致）、`ServerContext`（metainfo 元数据注入）
- `RunServer` 变参扩展：`WithOnReady`/`WithReadyAddr`/`WithReadyProbeTimeout`
  （kitex 无监听就绪 introspection，探活目标必须显式给出；未指定地址时 onReady
  在 Run 前同步执行，注册窗口毫秒级）

### Changed
- 依赖升级：registry v0.4.0 / nns v0.4.0 / core v0.7.0（前两者包提升至模块根）

## [v0.5.6] — 2026-10-17

- bootstrap 地板 v0.5.2 → v0.5.3；nns 地板 v0.3.4 → v0.3.5

## [v0.5.5] — 2026-10-17

- pkg 地板 v0.11.0；concurrency 地板 v0.5.4

## [v0.5.4] — 2026-10-17

- fix(deps): pkg 地板 v0.9.3 → v0.10.0（拆分版，零代码改动）；concurrency 地板 v0.5.2 → v0.5.3

## [v0.5.3] — 2026-10-17

- fix(lifecycle): suite_test 迁移 logx/shutdown → core/lifecycle（SA1019）；fix(deps): bootstrap 地板 v0.5.1 → v0.5.2

## [v0.5.2] — 2026-10-17

- fix(deps): 内部依赖地板全量对齐最新——bootstrap v0.5.1、concurrency v0.5.2、core v0.6.0、logx v0.5.0（kitexlog v0.1.1）、metrics v0.1.6、nns v0.3.4、registry v0.3.1、pkg v0.9.3；go 维持 1.26.0（kitex/OTel 生态要求）

## [v0.5.1] — 2026-10-17

- bootstrap 结构重置对齐（v0.5.0 起包提升至模块根）：`kitex/kitex/suite_test.go` 的 import 由旧路径 `github.com/oekit/bootstrap/bootstrap` 改为模块根；依赖地板 bootstrap v0.4.1 → v0.5.0（旧版本 tag 已随结构重置清空）

## [v0.5.0] — 2026-10-16

### Added
- 收编 `github.com/oekit/istio` 微库为本仓子包 `istio/`：Kitex xDS 动态熔断
  （Proxyless 对接 Istio，`InitXDS`/`NewXDSClientOption`），新增依赖
  `github.com/kitex-contrib/xds v0.4.2`；原独立微库同步退役，迁移方式：
  `github.com/oekit/istio` → `github.com/oekit/kitex/istio`（包名不变）

## [v0.4.1] — 2026-10-16

- 结构与文档收口：go.sum 发布哈希对齐、README 定稿
  （模块路径维持 `github.com/oekit/kitex`，`kitex/` 核心子包、package kitex）

## [v0.3.10] — 2026-10-16

- **refactor**：klog→logx 日志桥接（`kitex.NewLogger`）迁至
  [oekit/logx](https://github.com/oekit/logx) 的 `kitexlog` 子包；本包保留
  `kitex.NewLogger` **Deprecated 别名**（委托 `kitexlog.NewLogger`，行为完全一致，
  含 hlog 后端递归 panic 守卫与 caller-skip），未来 major 版本移除。零行为变更，
  只需要日志桥接的用户可改依赖 `github.com/oekit/logx/kitexlog` 以摆脱重型 kitex 模块
- **build**：`github.com/oekit/logx` 依赖升至 v0.2.0，并新增
  `github.com/oekit/logx/kitexlog v0.1.0`——logx 已拆分为嵌套多模块仓，
  `kitexlog` 成为目标模块（import 路径不变）；两 tag（`v0.2.0`/`kitexlog/v0.1.0`）
  推送后 CI 方可拉取，本地开发经 go.work replace 解析

> **ℹ️ 本版本的 tag 发布时刻晚于同线的 `v0.4.1`**（`v0.3.10` 的 tag 于
> **2026-10-16 08:39:16 +0800** 推送，而 `v0.4.1` 的 tag 早在 **10-15 16:48:56**）
> ——**版本号在发布时间线上回退**。本版本内容属主线序列（见上），但远端
> 「按发布时刻排序」与「按版本号排序」不一致。事实声明见
> [oekit/kitex#33](https://github.com/oekit/kitex/issues/33)；跨仓门禁口径见
> [oekit/matrix-tools#88](https://github.com/oekit/matrix-tools/issues/88)。

## [v0.3.9] — 2026-10-15

- build: 最低 Go 版本 1.26（依赖相应调整；CI/lint 同步）——对应提交 `97617cb`
  「build: 最低 Go 版本降至 1.26（依赖相应调整；CI/lint 同步）」

> **⚠️ 本版本的 tag 发布于 2026-10-15 19:32:06 +0800，晚于同线的 `v0.4.1`
> （10-15 16:48:56）2h43m** ——**版本号在发布时间线上回退**。
> 本版本此前**没有 CHANGELOG 版本节**（本节为 2026-10-23 补齐）：tag 早已发布，
> GitHub Release 在，Go module proxy 上可解析 ⇒ **保留不删**（删 tag / 重推 =
> 已缓存消费方集体中毒）。
> **当前请使用主线版本**（`v0.6.5+`）。注意 `v0.6.0` 起「主包提升至模块根」
> （`github.com/oekit/kitex/kitex` → `github.com/oekit/kitex`），本版本仍是旧的
> 双层布局。事实声明见 [oekit/kitex#33](https://github.com/oekit/kitex/issues/33)；
> 跨仓门禁口径见 [oekit/matrix-tools#88](https://github.com/oekit/matrix-tools/issues/88)。

## [v0.1.0] — 2026-10-15

自 ekit v0.34.0（git.enjoye.top/enjoydream/ekit，冻结维护）拆分而来的初始公开版本，完成拆分稳定化：模块路径统一为 `github.com/oekit/kitex`，多轮拆分/合并收敛至当前模块边界，组织基建（共享 CI workflow、golangci v2、Dependabot）就位。