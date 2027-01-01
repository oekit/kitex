// Package rpcx 提供 CloudWeGo Kitex 客户端的通用构造约定。
//
// 统一组装 NNS 服务发现（优先，含静态回退）、RPC/连接超时、OTel 链路、方法级
// 指标，以及可选的 trace_id 跨 Kitex 边界 TTHeader 持久 metainfo 透传
// （[WithTraceMiddleware]）。各业务服务只保留自己的发现名默认值、回退地址与
// 生成的 kitex_gen 客户端类型。
//
// NNS 可用时经 nnskitex resolver 解析实例，静态回退地址在 NNS 缺失时生效；
// 不同 NNS 客户端不共享 Kitex 的负载均衡缓存。
//
// 超时默认值：RPC [DefaultRPCTimeout] 60s（治理类上限）、建连
// [DefaultConnectTimeout] 2s（探测类区间）；经 [NewOptions] 位置参数与
// [WithRPCTimeout] / [WithConnectTimeout] 覆盖，显式传非正值判错。
//
// 生命周期: Experimental
package rpcx
