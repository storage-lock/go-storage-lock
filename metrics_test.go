package storage_lock

import (
	"context"
	"testing"
	"time"

	"github.com/storage-lock/go-events"
)

func TestLatencyHistogramBucketBoundaries(t *testing.T) {
	h := NewLatencyHistogram([]time.Duration{time.Millisecond, 10 * time.Millisecond, time.Second})

	// 上界含：1ms 落在第一个桶，不是第二个。
	h.Observe(time.Millisecond)
	// 刚好超过边界落下一桶。
	h.Observe(time.Millisecond + time.Nanosecond)
	h.Observe(10 * time.Millisecond)
	h.Observe(500 * time.Millisecond)
	h.Observe(2 * time.Second)       // 超出最大边界 → 最后一桶
	h.Observe(-3 * time.Millisecond) // 负值按 0

	snap := h.Snapshot()
	if len(snap.Bounds) != 3 || len(snap.Counts) != 3 {
		t.Fatalf("snapshot shape = %+v", snap)
	}
	want := []uint64{2, 2, 2}
	for i, w := range want {
		if snap.Counts[i] != w {
			t.Fatalf("bucket %d (%s) = %d, want %d; snapshot = %+v", i, snap.Bounds[i], snap.Counts[i], w, snap)
		}
	}
	if snap.Count != 6 {
		t.Fatalf("count = %d, want 6", snap.Count)
	}
	if snap.Bounds[2] != "+Inf" {
		t.Fatalf("last bound should be +Inf, got %q", snap.Bounds[2])
	}
}

func TestLatencyHistogramSumsAndDefaults(t *testing.T) {
	h := NewLatencyHistogram(nil) // 空边界退回默认桶
	if h.Len() != len(DefaultLatencyBuckets) {
		t.Fatalf("len = %d, want %d", h.Len(), len(DefaultLatencyBuckets))
	}
	h.Observe(3 * time.Millisecond)
	h.Observe(4 * time.Millisecond)
	snap := h.Snapshot()
	if snap.Sum != (7 * time.Millisecond).String() {
		t.Fatalf("sum = %q, want %q", snap.Sum, (7 * time.Millisecond).String())
	}

	// 非正边界被丢弃，全为负值时退回默认桶。
	h2 := NewLatencyHistogram([]time.Duration{-time.Second, 0})
	if h2.Len() != len(DefaultLatencyBuckets) {
		t.Fatalf("all-invalid bounds should fall back to defaults, len = %d", h2.Len())
	}

	// nil receiver 不 panic。
	var nilH *LatencyHistogram
	nilH.Observe(time.Second)
	if got := nilH.Snapshot(); got.Count != 0 || len(got.Bounds) != 0 {
		t.Fatalf("nil snapshot = %+v", got)
	}
}

func TestLockMetricsAcquireLatencyThroughRealLock(t *testing.T) {
	ctx := context.Background()
	store := newMockSubscribeStorage()
	metrics := NewLockMetricsWithBuckets([]time.Duration{
		time.Millisecond, 100 * time.Millisecond, time.Minute, 2 * time.Minute,
	})
	options := NewStorageLockOptionsWithLockId("metrics-histogram")
	options.EventListeners = append(options.EventListeners, metrics.Listener())
	options.DisableWatchDog = true
	options.VersionMissRetryInterval = 20 * time.Millisecond

	holder, err := NewStorageLockWithOptions(store, options)
	if err != nil {
		t.Fatal(err)
	}
	if err := holder.TryLock(ctx, "holder"); err != nil {
		t.Fatal(err)
	}

	// 竞争的调用方使用同一个存储、同一把锁 id，阻塞等待。
	waiterOptions := NewStorageLockOptionsWithLockId("metrics-histogram")
	waiterOptions.EventListeners = append(waiterOptions.EventListeners, metrics.Listener())
	waiterOptions.DisableWatchDog = true
	waiterOptions.VersionMissRetryInterval = 20 * time.Millisecond
	waiter, err := NewStorageLockWithOptions(store, waiterOptions)
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		done <- waiter.Lock(ctx, "waiter")
	}()
	time.Sleep(120 * time.Millisecond) // 让 waiter 至少经历几轮 Sleep
	if err := holder.UnLock(ctx, "holder"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("waiter.Lock = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("waiter did not acquire")
	}
	if err := waiter.UnLock(ctx, "waiter"); err != nil {
		t.Fatal(err)
	}

	snap := metrics.Snapshot()
	if snap.Acquired != 2 {
		t.Fatalf("acquired = %d, want 2; snapshot = %+v", snap.Acquired, snap)
	}
	if snap.AcquireLatency.Count != 2 {
		t.Fatalf("acquire latency samples = %d, want 2", snap.AcquireLatency.Count)
	}
	// waiter 的获取耗时远大于 100ms（等待了 120ms），应落在 100ms-1m 桶。
	lastBucket := len(snap.AcquireLatency.Counts) - 1
	var slow uint64
	for _, c := range snap.AcquireLatency.Counts[1:3] {
		slow += c
	}
	if slow == 0 {
		t.Fatalf("waiter acquire latency not bucketed as slow; snapshot = %+v", snap.AcquireLatency)
	}
	if snap.AcquireLatency.Counts[lastBucket] != 0 {
		t.Fatalf("no sample should overflow +Inf; snapshot = %+v", snap.AcquireLatency)
	}
	// 等待时长：waiter 至少积累了几轮 20ms 休眠，落进 >=100ms 的桶。
	if snap.WaitDuration.Count != 1 {
		t.Fatalf("wait duration samples = %d, want 1; snapshot = %+v", snap.WaitDuration.Count, snap.WaitDuration)
	}
	if snap.WaitDuration.Counts[2] == 0 {
		t.Fatalf("wait duration should land in >=100ms bucket; snapshot = %+v", snap.WaitDuration)
	}
}

func TestLockMetricsFailedAcquireLeavesNoPending(t *testing.T) {
	store := newMockSubscribeStorage()
	metrics := NewLockMetrics()
	newOptions := func() *StorageLockOptions {
		o := NewStorageLockOptionsWithLockId("metrics-fail")
		o.EventListeners = append(o.EventListeners, metrics.Listener())
		o.DisableWatchDog = true
		o.VersionMissRetryInterval = 5 * time.Millisecond
		return o
	}
	holder, err := NewStorageLockWithOptions(store, newOptions())
	if err != nil {
		t.Fatal(err)
	}
	if err := holder.TryLock(context.Background(), "holder"); err != nil {
		t.Fatal(err)
	}
	// 另一个实例的 owner 不同，占不到锁，等到 ctx 超时退出（发布 timeout）。
	other, err := NewStorageLockWithOptions(store, newOptions())
	if err != nil {
		t.Fatal(err)
	}
	before := metrics.Snapshot()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	if err := other.Lock(ctx, "other"); err == nil {
		t.Fatal("expected Lock to time out")
	}

	metrics.mu.Lock()
	pending := len(metrics.pending)
	metrics.mu.Unlock()
	if pending != 0 {
		t.Fatalf("failed acquire left %d pending entries", pending)
	}
	after := metrics.Snapshot()
	if after.AcquireLatency.Count != before.AcquireLatency.Count {
		t.Fatalf("failed acquire must not record latency, before=%+v after=%+v", before.AcquireLatency, after.AcquireLatency)
	}
	if after.WaitDuration.Count != before.WaitDuration.Count {
		t.Fatalf("failed acquire must not record wait duration, before=%+v after=%+v", before.WaitDuration, after.WaitDuration)
	}
	// busy 计数用于确认事件确实走过了监听器。
	if after.Busy <= before.Busy {
		t.Fatalf("expected busy events to be counted, before=%+v after=%+v", before, after)
	}
}

func TestLockMetricsHistogramRecordsSingleEventPair(t *testing.T) {
	metrics := NewLockMetrics()
	ctx := context.Background()

	root := events.NewEvent("manual").SetOwnerId("o").SetType(events.EventTypeLock)
	root.AddActionByName(ActionLockBegin)
	metrics.On(ctx, root)

	sleep := root.Fork()
	sleep.AddAction(events.NewAction(ActionSleep).AddPayload(PayloadSleep, 30*time.Millisecond))
	metrics.On(ctx, sleep)

	sleep2 := root.Fork()
	sleep2.AddAction(events.NewAction(ActionSleep).AddPayload(PayloadSleep, 10*time.Millisecond))
	metrics.On(ctx, sleep2)

	success := root.Fork()
	success.AddAction(events.NewAction(ActionLockSuccess))
	success.End()
	metrics.On(ctx, success)

	snap := metrics.Snapshot()
	if snap.Acquired != 1 {
		t.Fatalf("acquired = %d, want 1", snap.Acquired)
	}
	if snap.AcquireLatency.Count != 1 {
		t.Fatalf("acquire latency count = %d, want 1", snap.AcquireLatency.Count)
	}
	if snap.WaitDuration.Count != 1 {
		t.Fatalf("wait duration count = %d, want 1", snap.WaitDuration.Count)
	}
	snap2 := metrics.Snapshot()
	// 累计等待 40ms，应落在 25ms-50ms 桶（索引 4）。
	if snap2.WaitDuration.Counts[4] != 1 {
		t.Fatalf("wait duration bucket 4 = %d, want 1; snapshot = %+v", snap2.WaitDuration.Counts[4], snap2.WaitDuration)
	}
	if snap2.WaitDuration.Sum != (40 * time.Millisecond).String() {
		t.Fatalf("wait sum = %q, want %q", snap2.WaitDuration.Sum, (40 * time.Millisecond).String())
	}
	metrics.mu.Lock()
	defer metrics.mu.Unlock()
	if len(metrics.pending) != 0 {
		t.Fatalf("pending should be empty, got %d", len(metrics.pending))
	}
}
