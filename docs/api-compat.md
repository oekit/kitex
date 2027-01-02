# API 兼容口径

> **口径单源**：三档分级、breaking 定义、`since` 复算公式、嵌套模块边界与
> `symbols` `remove` 纪律统一见 [`oekit/matrix-tools/docs/api-lifecycle-guide.md`](https://github.com/oekit/matrix-tools/blob/main/docs/api-lifecycle-guide.md)。

本仓按 oekit 的 api-lifecycle 治理清单管理导出面稳定性：各模块的
`api-lifecycle.yaml` 是声明面，各包 package doc 的 `// 生命周期: <级别>` 标记是
可执行面，`matrix-tools/scripts/api_lifecycle_gate.py` 在 CI 双向核对「清单 ↔
包注释标记 ↔ 生产包集合」三处一致（新增包未登记 / level 与标记不一致 / 标记
缺失或重复 ⇒ 红），并开启 `--check-compat-doc` 核对本表与各模块台账的
level / since 逐条一致。

## 三档定义

- **Experimental**：可随时改、删、拆，不承诺任何兼容；升级风险自负。适用于
  消费方为零、接口仍在演进、`internal/` 内部件、测试辅助/生成代码类的包。
- **Stable**：同一 minor 线内只允许 additive（新增导出符号、新增方法且给零值
  默认实现、新增错误值）；跨 minor 需要破坏性变更时，先走降级流程（降为
  Experimental + 公告）再改——降级是承诺的兑现方式，不是违约。
- **Deprecated**：本身仍按 Stable 兼容，但必须给替代符号与迁移路径；删除只
  发生在 minor 版本边界，且 CHANGELOG 必须带 BREAKING 段。

`breaking = 改已有导出符号的签名 / 改可观测语义 / 改默认值 / 删导出符号`。
修 bug（行为向文档已声明的语义收敛）不算 breaking。

## 本仓承诺

`since` 列即各包**当前级别的承诺起点**（口径书第二节公式）：

| 模块 | 包 | 级别 | since | 说明 |
|---|---|---|---|---|
| 根模块 | `.`（根包） | Stable | v0.11.1 | Kitex server/client 一站式集成（RunServer 就绪门、NewServer/NewClient、WithBizErrorBridge、panic 中间件、DNS 备用 resolver） |
| 根模块 | `chainmw` | Experimental | v0.13.0 | core/chain 中间件栈接入 Kitex（ToKitex/ServerContext） |
| 根模块 | `dualcontract` | Experimental | v0.8.0 | hz/kitex 双传输契约防漂移原语（ShapeOf/DiffShapes/AssertSameShape + 幂等键常量） |
| 根模块 | `kitexmeta` | Experimental | v0.6.1 | kitex transmeta ↔ traceid 元数据透传桥 |
| 根模块 | `nns` | Experimental | v0.18.0 | NNS 门面到 Kitex 的适配器（NewRegistry：mock/静态实例/缓存 + singleflight） |
| 根模块 | `registry` | Stable | v0.18.0 | registry SPI 到 Kitex 的注册/解析适配器（NewRegistry/NewResolver） |
| 根模块 | `rpcx` | Experimental | v0.16.0 | Kitex 客户端通用构造约定（NNS 发现/静态回退、超时、方法级指标、可选 suite 注入、trace_id TTHeader 透传） |
| 根模块 | `transportx` | Experimental | v0.6.0 | Kitex ctx → core/transport 适配（metainfo 后端 + 原地写语义） |
| 根模块 | `thrift2openapi` | Experimental | v0.18.0 | thrift IDL（api.* 注解）→ OpenAPI 3.0 生成器 CLI（package main；原纯 CLI 嵌套模块已并回根模块，同批路径拍平 cmd/thrift2openapi → thrift2openapi） |
| 根模块 | `kitexprom` | Experimental | v0.18.0 | kitex-contrib/monitor-prometheus 桥接（方法级 RPC 指标进调用方 Registry） |
| 根模块 | `internal/e2e` | Experimental | v0.8.7 | 本仓共用的 kitex e2e 测试基座（startEchoServer，internal 挡外部引用） |
| 根模块 | `internal/e2e/kitex_gen/kitex/echo` | Experimental | v0.1.0 | Kitex 生成的 echo IDL 代码（e2e 自用生成代码，internal） |
| 根模块 | `internal/e2e/kitex_gen/kitex/echo/echoservice` | Experimental | v0.1.0 | Kitex 生成的 echoservice 服务桩（e2e 自用生成代码，internal） |
| nacosgov | `.`（根包） | Experimental | v0.2.1 | Nacos 治理配置族（GovernanceConfig 类别 dataId：retry/rpc_timeout/circuit_break/degradation/limit + Client/ServerSuite + RunWithGovernance） |
| istio | `.`（根包） | Experimental | v0.1.0 | Kitex xDS / Proxyless / Istio 集成桥接（InitXDS/NewXDSClientOption） |
| observability/tracing/instrumentation/kitexotel | `.`（根包） | Stable | v0.1.0 | Kitex OTel tracing/metrics 一键接入（NewServerTracingSuite/NewClientTracingSuite + 选项族） |

`since` 的口径 = **当前级别承诺的起点**（口径书第二节唯一公式）：该包最后一次
已公告 breaking 之后的下一个已发布版本；若自落地以来从未有过 breaking，则取
该包首次落地的已发布版本——最后一次 breaking 当版仍含破坏性变更，承诺自其后
的第一个发布版起。各模块台账（`api-lifecycle.yaml`）与本表逐条对齐，任一侧
变更必须同 PR 改另一侧。

Stable 承诺覆盖：导出符号的存在性、签名、文档化的可观测语义。不覆盖：未导出
符号、内部实现、日志/错误文案的逐字措辞（除非 godoc 明确将其声明为契约）。

本波无 Deprecated 包，也无已标 `// Deprecated:` 的导出符号；四份清单的
`symbols` 段均为空。

## 分级依据（可复算）

消费方口径：oekit 工作区内除 kitex 自身外的全部 git 仓，逐仓扫 HEAD 源码里
`github.com/oekit/kitex` 及其子包的 import（生产 import 与 `_test.go` 分列；
oekit BOM 仓 `matrix.go` 的元数据字符串不算 import）；计数单位 = 消费方仓数 +
import 文件数。同仓嵌套模块的自用不计外部下游。

根模块已公告 breaking（均见 CHANGELOG 对应版本节）：v0.6.0（主包提升至模块
根）、v0.7.0（kitexotel/istio 拆嵌套模块 + 根包 tracing suite 迁出）、
v0.7.19/v0.8.0（#209 裸 Option → DualContractOption 改名随 v0.7.19 tag 首发
上代理；v0.8.0 删 NewLogger 别名 + 熔断指标迁类型化入口）、v0.11.0（Nacos
治理族下沉 nacosgov 嵌套模块）。

- **根包 `.`**：1 个仓——生产 1 个 import 文件（kitex-examples server）+ oekit
  BOM 快照登记。v0.11.0 后导出面零变化（v0.11.1 薄壳化「选项零 breaking」、
  v0.11.2 kitexmeta 修复）⇒ Stable，承诺自 v0.11.1（最后 breaking v0.11.0 的
  下一发布版）起。
- **registry**：1 个仓——生产 2 个 import 文件（kitex-examples）。自
  v0.1.0 首发零已公告 breaking（v0.8.5/#212 预算化 additive、v0.11.1 薄壳化
  明示零 breaking）；v0.13.0 BREAKING 兼容清理删除不可用的导出
  `ResolverOption` 及 `NewResolver` 的 `opts ...ResolverOption` 形参；
  v0.18.0 BREAKING 路径拍平 `registry/kitex` → `registry`（对齐 hertz/registry
  孪生的平铺形态与 ereg 别名；import 路径变更、导出签名零变化）⇒
  Stable，承诺自 **v0.18.0** 起算。
- **chainmw**：外部生产消费方 0 个仓；v0.6.0 立包，v0.9.0 为 additive；v0.13.0
  BREAKING 兼容清理：`ToKitex`/`ServerContext` 返回 `endpoint.Middleware`
  （参数 `endpoint.Endpoint`，可直接传给 `server.WithMiddleware`）⇒
  Experimental，承诺自 **v0.13.0** 起算。
- **transportx**：外部生产消费方 0 个仓；v0.6.0 立包，此后零 breaking
  （v0.9.0 ReplyHeader no-op 修复属向文档语义收敛的 bug 修复）⇒
  Experimental，承诺自 v0.6.0 起。
- **dualcontract**：外部生产消费方 0 个仓；v0.7.12 立包，#209 裸 Option →
  DualContractOption 编译期改名已随 v0.7.19 tag 首发收口 ⇒ Experimental，
  承诺自 v0.8.0（该 breaking 的下一发布版）起。
- **kitexmeta**：外部生产消费方 0 个仓；v0.6.0 迁移至模块根（导入路径 breaking）
  ⇒ Experimental，承诺自 v0.6.1 起。
- **nns**：外部生产消费方 0 个仓（kitex-examples 走 registry）；
  自 v0.1.0 零已公告 breaking（#212/#398 additive；v0.10.4 薄壳化签名不变、
  错误前缀变更已文档化「调用方不应解析文案」）；v0.18.0 BREAKING 路径拍平
  `nns/kitex` → `nns`（同批，import 路径变更、导出签名零变化）⇒
  Experimental，承诺自 v0.18.0 起。
- **kitexprom**：外部生产消费方 0 个仓；自 v0.1.0 零已公告 breaking
  （v0.11.1 构造期 fail-fast 为仓规收敛）；v0.18.0 BREAKING 路径拍平
  `observability/metrics/instrumentation/kitexprom` → `kitexprom`（对齐 hertz
  孪生 hertzotel / hertztracer 的单层形态；import 路径变更、签名零变化）
  ⇒ Experimental，承诺自 v0.18.0 起。
- **internal/e2e 与 kitex_gen 两生成包**：internal 约束外部引用恒为 0
  ⇒ Experimental；`internal/e2e` 首次落地 v0.8.7（#301/#305 收编），生成包
  首次落地 v0.1.0。
- **nacosgov `.`**：外部生产消费方 0 个仓（v0.11.0 下沉时 grep 核实「全矩阵
  零外部生产消费方」）。嵌套线 breaking：v0.2.0 ClientSuite.Close → Close(ctx)
  （已公告）⇒ Experimental，承诺自 v0.2.1（最后 breaking 的下一发布版）起。
- **istio `.`**：外部消费方 0 个仓；嵌套线 v0.1.0 首版、零 breaking（v0.7.0
  仅锁步版本号修 #44）⇒ Experimental，承诺自 v0.1.0 起。
- **kitexotel `.`**：1 个仓——生产 2 个 import 文件（kitex-examples）。
  suite 形态承自 ekit 拆分前实现；嵌套线 v0.1.0 首发以来零已公告 breaking
  （v0.7.0 仅锁步版本号修复，其后均为地板对齐/修复/测试对齐）⇒ Stable，
  承诺自 v0.1.0 起。
- **thrift2openapi**：纯 CLI 工具（package main，无库消费面，外部生产消费方
  0 个仓）。原为嵌套模块 cmd/thrift2openapi/vX.Y.Z 线（v0.1.0 起，thriftgo 解析器
  隔离在此）；2027-01 并回根模块——依赖增量实测 0 模块（thriftgo / yaml.v3 已在根
  require 图内）；since 按复算公式取首次含该包目录的顶层 tag v0.7.12；v0.18.0
  BREAKING 路径拍平 `cmd/thrift2openapi` → `thrift2openapi`（go install 行变更，
  package main 零库消费面、签名零变化）⇒ 承诺自 v0.18.0 起算。

`since` 复算方法（根模块按顶层 tag 线；嵌套模块按各自 `<rel>/vX.Y.Z` 线）：

```sh
sha=$(git log --diff-filter=A --format=%H -- <包目录> | tail -1)
git tag --contains "$sha" --sort=v:refname | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | head -1
```

## 嵌套模块各自成册

`nacosgov/`、`istio/` 与 `observability/tracing/instrumentation/kitexotel/`
自带 `go.mod`（module `github.com/oekit/kitex/nacosgov`、`.../istio`、
`.../observability/tracing/instrumentation/kitexotel`）与各自的
`<rel>/vX.Y.Z` tag 线，是**独立模块**：根模块清单不登记它们的包，它们各自有
`api-lifecycle.yaml`，CI 对已建册的四个模块各跑一次门禁（判据按各自 `go.mod`
读 module 路径，replacement 只允许指向本模块内的符号）。

嵌套模块 `cmd/thrift2openapi/` 已并回根模块（2027-01）：独立的
`cmd/thrift2openapi/go.mod` 已删除，不再有 `cmd/thrift2openapi/vX.Y.Z` tag 线，
其包成为根模块生产包并由根清单登记为 Experimental（依赖增量实测 0 模块：
thriftgo / yaml.v3 已在根 require 图内）。消费方 import 路径在并回时不变（v0.18.0 另行路径拍平 cmd/thrift2openapi →
thrift2openapi，go install 行需同步）；若同时 require
旧嵌套模块版本与新根模块版本会撞同包 ambiguous import，需移除旧嵌套 require。

## 维护纪律

- 新增生产包 ⇒ 同步登记对应模块的 `api-lifecycle.yaml` + 在 package doc 加
  标记，否则 CI 的 API Lifecycle job 判红；
- 包定级变更（升/降级）⇒ 同步改清单、包注释标记与本文档；
- 退役导出符号 ⇒ 源码标 `// Deprecated:` 并在清单 `symbols:` 段登记
  since/remove/reason/replacement，到期未删即门禁红；
- **台账与本文档同 PR 改**：任一模块台账的 `since` 变更时，本文的承诺表必须
  同 PR 更新（registry#354 的教训：台账与汇总表劈叉即漂移）。
