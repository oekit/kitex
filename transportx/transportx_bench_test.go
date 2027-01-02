package transportx

import (
	"context"
	"testing"
)

// BenchmarkMetaHeader_SetManyKeys 量写侧开销：n 个键的连续 Set。
//
// 旧实现每次写都克隆整张叠加层并叠一层 ctx value（O(n²) 拷贝），本组
// 基准钉住共享容器原地写后的分配与耗时形态。
func BenchmarkMetaHeader_SetManyKeys(b *testing.B) {
	keys := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ctx := context.Background()
		tr := &serverTransport{box: &ctx}
		h := tr.RequestHeader()
		for _, k := range keys {
			h.Set(k, "value")
		}
	}
}

// BenchmarkMetaHeader_ValuesAndKeys 量读侧开销：多值键上的 Values + Keys。
func BenchmarkMetaHeader_ValuesAndKeys(b *testing.B) {
	ctx := context.Background()
	tr := &serverTransport{box: &ctx}
	h := tr.RequestHeader()
	for _, k := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		h.Set(k, "v")
		h.Add(k, "v2")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = h.Values("d")
		_ = h.Keys()
	}
}
