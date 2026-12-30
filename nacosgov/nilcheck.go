package nacosgov

import "reflect"

// isNilInterface 判定接口值是否为 nil（含 typed-nil，#544）：无类型 nil 直接
// 判等；指针/映射/切片/通道/函数等可 nil 种类用反射 IsNil 判定。
//
// NewGovernanceConfig 的 must-not-be-nil 客户端守卫共用此判据：接口恒等判定
// 只挡无类型 nil，(*config_client.ConfigClient)(nil) 这类 typed-nil 会绕过
// 守卫构造成功，首个治理订阅点（NewClientSuite + WithRetry → subscribe →
// ListenConfig）在 nil 接收者上 panic。同族口径：registry#429
// nacosimpl.isNilInterface、authx validator、pkg/webhook isNilInterface。
func isNilInterface(v any) bool {
	if v == nil {
		return true
	}
	switch rv := reflect.ValueOf(v); rv.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return rv.IsNil()
	default:
		return false
	}
}
