// Package nacosgov 提供 Kitex 的 Nacos 治理配置族：[GovernanceConfig] 订阅
// Nacos 配置中心（retry / rpc_timeout / circuit_breaker / limiter 四类策略
// dataId + WithGovernanceTemplate 统一治理模板），经 [ClientSuite] /
// [ServerSuite] 聚合为 kitex client/server Option 并热更新到运行时。
//
// # 构造 → 接线 → 优雅关停全链（bootstrap.App 宿主）
//
// 治理组件的关停面经 [RunWithGovernance] 接进宿主生命周期——重复 Run 幂等
// （组件级 CAS 闸，AddResource 本身 append-only 无去重），位次推导与调用序
// 契约（含反例）见该函数的 godoc，此处给全链示例：
//
//	import (
//	    "github.com/oekit/bootstrap"
//	    "github.com/oekit/kitex/nacosgov"
//	    "github.com/oekit/registry/nacos"
//	)
//
//	cfgCli, _ := nacos.NewConfigClient(nacos.Bootstrap{...}) // ekit 配置客户端
//	gov, err := nacosgov.NewGovernanceConfig(cfgCli)
//	if err != nil {
//	    return err
//	}
//	suite := nacosgov.NewClientSuite("my-svc", "echo-service", gov,
//	    nacosgov.WithRetry(), nacosgov.WithRPCTimeout(), nacosgov.WithCircuitBreaker())
//	ssuite := nacosgov.NewServerSuite("my-svc", gov, nacosgov.WithLimiter())
//
//	b, _ := bootstrap.New(bootstrap.WithServiceName("my-svc"))
//	b.Run(func(app *bootstrap.App) error {
//	    // ① 先接线关停（必须在 RunServer / client closer 注册之前——
//	    //    PhaseClose 逆序窗，先注册 ⇒ 后执行，gov/suite 落关停尾窗）
//	    if err := nacosgov.RunWithGovernance(app, gov, suite); err != nil {
//	        return err
//	    }
//	    // ② server / client 照常构造装配
//	    cli := echo.NewClient("echo-service", client.WithSuite(suite),
//	        suite.TemplateTimeoutOptions()...)
//	    app.AddResource("echo-client", cli.Close) // client closer（可选）
//	    svr := echo.NewServer(new(Impl), server.WithSuite(ssuite))
//	    // ③ RunServer 注册 server closer（后注册 ⇒ 先关闭，先停流量）
//	    kitex.RunServer(app, "kitex-echo", svr,
//	        kitex.WithOnReady(func(ctx context.Context) { app.Ready() }))
//	    <-app.Context().Done() // 阻塞直到优雅关闭
//	    return nil
//	})
//
// 优雅关停序（bootstrap.App，lifecycle PhaseClose 逆序窗，结构保证）：
//
//	kitex server closer（停流量）
//	  → echo client closer（client 退场）
//	    → ClientSuite.Close（收 retry 容器熔断面板 / cb 状态轮询器）
//	      → GovernanceConfig.Close（断 Nacos 订阅通道——连接面最后断）
//
// 订阅健康（#315）可查：[GovernanceConfig.SubscriptionStates] / Degraded
// 暴露每个 dataId 的监听注册 / 首拉 / 后台退避重试状态；订阅失败不 panic，
// 后台按指数退避自动重连。
//
// # 形态裁决：为什么接线面住在 nacosgov 而不是根模块 RunServer option
//
// 候选形态是根模块 kitex.RunServer 挂 WithGovernance(gov, suite) option，
// 未采纳，理由：
//
//  1. 嵌套模块隔离红线（决定性）：nacosgov 是独立嵌套模块，**不 require
//     父模块、父模块零消费本包符号**（kitex#376 下沉的动机就是把 nacos-sdk
//     的 60+ 传递依赖挡在根模块之外）。根模块 RunServerOption 要接
//     gov/suite 必须 import 本包 ⇒ nacos-sdk 全家桶拖回根依赖面，恰好复活
//     下沉要消灭的依赖税。架构上不可行。
//  2. 域错位：RunServer 是 server 域入口，ClientSuite 是 client 域资源；
//     纯 client 进程（网关）无 server 可挂，多 server 进程会把同一 suite
//     接线多次（幂等闸能挡住，但语义失真）。
//  3. 家族先例：nns.RunWithLifecycle 住在 nns 模块（不是 bootstrap 仓），
//     取最小契约 lifecycle.App，bootstrap.App 隐式满足、零适配；bootstrap/
//     nacos 的 WithNNS 组件形态则要求消费方进 bootstrap 仓组件体系——
//     nacosgov 不 require bootstrap 仓，加依赖违背隔离纪律。
//  4. 「消费方一行接入」由 RunWithGovernance 本身满足：一行
//     nacosgov.RunWithGovernance(app, gov, suite)，与
//     nns.RunWithLifecycle 同形状（lifecycle.App + 组件 + 幂等 closer 注册）。
//
// 生命周期: Experimental
package nacosgov
