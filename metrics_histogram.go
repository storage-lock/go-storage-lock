package storage_lock

import (
	"sort"
	"sync/atomic"
	"time"
)

// LatencyHistogram 是按固定桶累计耗时的直方图，零外部依赖。
//
// 为什么固定桶而不是精确记录每次耗时：分布式锁的耗时分布长尾很重，
// 保留每条样本既占内存又没法直接回答"95 分位是多少"。
// 固定桶让调用方能把 Snapshot 直接映射成 Prometheus 的
// histogram 或打印成表，且桶边界恒定，跨进程/跨版本可比。
type LatencyHistogram struct {
	bounds []time.Duration
	counts []atomic.Uint64
	sumNs  atomic.Int64
	total  atomic.Uint64
}

// DefaultLatencyBuckets 是从 1ms 到 10s 的默认桶边界（上界含）。
// 打印时最后一桶写作 "+Inf"。
var DefaultLatencyBuckets = []time.Duration{
	time.Millisecond,
	5 * time.Millisecond,
	10 * time.Millisecond,
	25 * time.Millisecond,
	50 * time.Millisecond,
	100 * time.Millisecond,
	250 * time.Millisecond,
	500 * time.Millisecond,
	time.Second,
	2500 * time.Millisecond,
	5 * time.Second,
	10 * time.Second,
}

// NewLatencyHistogram 用给定边界构造。边界会被排序去重；空或含非正值的
// 边界会被替换成 DefaultLatencyBuckets，避免出现"永远落不进任何桶"的样本。
func NewLatencyHistogram(bounds []time.Duration) *LatencyHistogram {
	clean := make([]time.Duration, 0, len(bounds))
	for _, b := range bounds {
		if b > 0 {
			clean = append(clean, b)
		}
	}
	sort.Slice(clean, func(i, j int) bool { return clean[i] < clean[j] })
	dedup := clean[:0]
	for i, b := range clean {
		if i == 0 || b != clean[i-1] {
			dedup = append(dedup, b)
		}
	}
	if len(dedup) == 0 {
		dedup = append(dedup, DefaultLatencyBuckets...)
	}
	h := &LatencyHistogram{bounds: dedup, counts: make([]atomic.Uint64, len(dedup))}
	return h
}

// Observe 记录一次耗时。负值按 0 处理（时钟抖动可能让差值轻微为负）。
func (h *LatencyHistogram) Observe(d time.Duration) {
	if h == nil || len(h.bounds) == 0 {
		return
	}
	if d < 0 {
		d = 0
	}
	idx := sort.Search(len(h.bounds), func(i int) bool { return d <= h.bounds[i] })
	if idx == len(h.bounds) {
		// 超出最大边界的样本归入最后一桶（最后一桶语义是 "+Inf"）。
		idx = len(h.bounds) - 1
	}
	h.counts[idx].Add(1)
	h.sumNs.Add(int64(d))
	h.total.Add(1)
}

// HistogramSnapshot 是直方图某一时刻的副本。
//
// Bounds 与 Counts 按同一顺序对应：Bounds[i] 是第 i 个桶的上界，
// Counts[i] 是落在该桶的样本数。最后一桶没有上界（包含所有更长样本）。
type HistogramSnapshot struct {
	Bounds []string `json:"bounds"`
	Counts []uint64 `json:"counts"`
	Sum    string   `json:"sum"`
	Count  uint64   `json:"count"`
}

// Snapshot 返回副本。各项分别原子读取，不是同一个瞬间，用于观测足够。
func (h *LatencyHistogram) Snapshot() HistogramSnapshot {
	if h == nil {
		return HistogramSnapshot{}
	}
	out := HistogramSnapshot{
		Bounds: make([]string, len(h.bounds)),
		Counts: make([]uint64, len(h.counts)),
		Sum:    time.Duration(h.sumNs.Load()).String(),
		Count:  h.total.Load(),
	}
	for i, b := range h.bounds {
		if i == len(h.bounds)-1 {
			out.Bounds[i] = "+Inf"
		} else {
			out.Bounds[i] = b.String()
		}
	}
	for i := range h.counts {
		out.Counts[i] = h.counts[i].Load()
	}
	return out
}

// Bucket 返回第 i 个桶的上界；越界返回 0。供测试与导出使用。
func (h *LatencyHistogram) Bucket(i int) time.Duration {
	if h == nil || i < 0 || i >= len(h.bounds) {
		return 0
	}
	return h.bounds[i]
}

// Len 返回桶的数量。
func (h *LatencyHistogram) Len() int {
	if h == nil {
		return 0
	}
	return len(h.bounds)
}
