package nacosgov

import (
	"context"
	"encoding/json"
	"sync/atomic"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/fallback"
	"github.com/cloudwego/kitex/pkg/rpcinfo"
	"github.com/cloudwego/kitex/pkg/utils"
	"github.com/oekit/logx"
)

// FallbackConfig 是 degradation 类别的单方法降级开关（JSON 值形态）。
//
// 配置格式（dataId: {clientService}.{serverService}.degradation）：
//
//	{
//	  "*":    {"enable": true},
//	  "echo": {"enable": false}
//	}
//
// 匹配语义：先找精确方法名，未命中再回落 "*" 通配；两者都无 ⇒ 不降级（原始
// 错误透传）。enable=false 的精确方法可覆盖通配开启——与 retry.Container 的
// 方法级遮蔽语义一致。
//
// kitex client.WithFallback 的 Policy 是构造期固定对象、**没有逐方法容器与
// Delete API** ⇒ 本类别走「配置覆盖默认」的全量替换语义（fullSyncApplier
// applyTable 模式）：每轮 Nacos 配置整体换掉内存快照，被移除的方法回到默认
// （不降级），Nacos 删除配置（空 content）即全部回默认。
type FallbackConfig struct {
	Enable bool `json:"enable"`
}

// fallbackController 持有 degradation 配置的最新只读快照（atomic.Pointer
// 免锁读——kitex fallback 在调用热路径上执行）。
type fallbackController struct {
	snap atomic.Pointer[map[string]FallbackConfig]
}

// enabled 判定该方法本次是否走降级：精确方法优先，其次 "*"，缺省 false。
func (c *fallbackController) enabled(method string) bool {
	p := c.snap.Load()
	if p == nil {
		return false
	}
	if cfg, ok := (*p)[method]; ok {
		return cfg.Enable
	}
	if cfg, ok := (*p)["*"]; ok {
		return cfg.Enable
	}
	return false
}

// newFallbackPolicyApplier 构造 degradation 配置的全量同步 applier：无逐方法
// API ⇒ 走 applyTable 整表替换（与 rpc_timeout 同构），null 值按删除处理。
func newFallbackPolicyApplier(ctrl *fallbackController) *fullSyncApplier[*FallbackConfig] {
	return &fullSyncApplier[*FallbackConfig]{
		parse: func(data string) (map[string]*FallbackConfig, error) {
			var raw map[string]*FallbackConfig
			if err := json.Unmarshal([]byte(data), &raw); err != nil {
				return nil, err
			}
			return raw, nil
		},
		normalize: func(method string, cfg *FallbackConfig) bool {
			if cfg == nil {
				govLog.Warn("degradation config null value treated as removal", "method", method)
				return false
			}
			return true
		},
		applyTable: func(configs map[string]*FallbackConfig) {
			snap := make(map[string]FallbackConfig, len(configs))
			for method, cfg := range configs {
				snap[method] = *cfg
			}
			ctrl.snap.Store(&snap)
		},
		onParseError: func(err error) {
			govLog.Error("parse degradation config failed", logx.ErrKey, err)
		},
	}
}

// newFallbackPolicy 构造对 Nacos degradation 配置敏感的动态 Policy：调用期
// 查快照判定方法是否启用降级，启用才调业务 fallback 函数，否则原样返回错误。
// ctx 由 kitex client 在 Call 内注入 rpcinfo（rpcinfo.NewCtxWithRPCInfo），
// 从中取 To().Method() 做匹配。
func newFallbackPolicy(ctrl *fallbackController, fn fallback.Func, reportAsFallback bool) *fallback.Policy {
	wrapped := func(ctx context.Context, args utils.KitexArgs, result utils.KitexResult, err error) error {
		if err == nil {
			return nil
		}
		method := ""
		if ri := rpcinfo.GetRPCInfo(ctx); ri != nil && ri.To() != nil {
			method = ri.To().Method()
		}
		if !ctrl.enabled(method) {
			return err
		}
		if fn == nil {
			return err
		}
		return fn(ctx, args, result, err)
	}
	p := fallback.NewFallbackPolicy(wrapped)
	if reportAsFallback {
		p = p.EnableReportAsFallback()
	}
	return p
}

// withFallback 订阅 Nacos degradation 配置并注入 client.WithFallback。
//
// dataId 格式: {clientService}.{serverService}.degradation
// 配置格式（JSON）见 [FallbackConfig]。业务降级响应由 fn 生成（kitex
// fallback.Func 口径：可回填 result 与返回降级错误；nil fn 时配置启用也无法
// 产生降级响应，原错误仍透传）。
//
// ⚠️ 与 retry 的组合语义（链内 vs 链外）：retry 在调用链内按方法重试/重放，
// fallback 位于整条链之后（kitex client.doFallbackIfNeeded）——只有重试耗尽
// 后的最终错误才会进入 fallback。两者可同时启用：retry 负责可重试故障的
// 自愈、degradation 负责最终失败的兜底；fn 拿到的 err 可能是 *retry.RetryExhausted
// 类收口错误（kitex 对重试耗尽的上抛形态），需要原错误时按 err 链判断。
// 不要用 fallback 模拟重试（它不是链内重放），也不要在 fn 内再发同步 RPC
// 递归调用同一 client 的降级路径（会自我放大）。
func withFallback(clientService, serverService string, gov *GovernanceConfig, fn fallback.Func, reportAsFallback bool) []client.Option {
	ctrl := &fallbackController{}
	dataID := gov.clientDataID(clientService, serverService, "degradation")
	applier := newFallbackPolicyApplier(ctrl)

	if err := gov.subscribe(dataID, func(data string) {
		if n := applier.applyConfig(data); n >= 0 {
			govLog.Info("degradation config updated", "dataId", dataID, "methods", n)
		}
	}); err != nil {
		// 状态已记入 gov.SubscriptionStates()，后台按指数退避自动重连（#315）。
		govLog.Warn("subscribe degradation config failed", "dataId", dataID, logx.ErrKey, err)
	}

	return []client.Option{client.WithFallback(newFallbackPolicy(ctrl, fn, reportAsFallback))}
}
