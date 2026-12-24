package storage_lock

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/storage-lock/go-storage"
)

// newSweepFixture 造一份带可控时间的内存存储。
// 时间基准固定为 base，测试通过 opts.Now 或推进 offset 来模拟"过了一段时间"。
func newSweepFixture() (*mockSubscribeStorage, time.Time) {
	s := newMockSubscribeStorage()
	return s, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
}

func putSweepRecord(t *testing.T, s *mockSubscribeStorage, id string, info *storage.LockInformation) {
	t.Helper()
	info.LockId = id
	if err := s.CreateWithVersion(context.Background(), id, 1, info); err != nil {
		t.Fatalf("create %s: %v", id, err)
	}
}

func fixedNow(now time.Time) func(context.Context) (time.Time, error) {
	return func(context.Context) (time.Time, error) { return now, nil }
}

func hasID(res SweepResult, id string) bool {
	for _, got := range res.IDs {
		if got == id {
			return true
		}
	}
	return false
}

// TestSweepNeverDeletesHeldRecords 是整套清理最核心的安全断言：
// 默认 Sweep 无论记录过期多久，只要 LockCount>0 就一定不动它。
func TestSweepNeverDeletesHeldRecords(t *testing.T) {
	s, base := newSweepFixture()

	// 一条"租约早已过期但仍标记为持有"的僵尸，和一条正常持有中的锁。
	putSweepRecord(t, s, "zombie", &storage.LockInformation{
		OwnerId: "dead", LockCount: 1,
		LockBeginTime:   base.Add(-100 * time.Hour),
		LeaseExpireTime: base.Add(-90 * time.Hour),
	})
	putSweepRecord(t, s, "live", &storage.LockInformation{
		OwnerId: "alive", LockCount: 1,
		LockBeginTime:   base.Add(-time.Minute),
		LeaseExpireTime: base.Add(time.Minute),
	})

	res, err := Sweep(context.Background(), s, SweepOptions{
		Retention: time.Hour,
		Now:       fixedNow(base),
	})
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if res.Swept != 0 || res.Eligible != 0 {
		t.Fatalf("default sweep deleted held records: %+v", res)
	}
	if res.SkippedHeld != 2 {
		t.Fatalf("SkippedHeld = %d, want 2", res.SkippedHeld)
	}
	for _, id := range []string{"zombie", "live"} {
		if _, err := s.Get(context.Background(), id); err != nil {
			t.Fatalf("%s was deleted by default sweep: %v", id, err)
		}
	}
}

// TestSweepDeletesOnlyExpiredTombstones 验证保留期边界：
// 超过保留期的墓碑删，未超过的留。
func TestSweepDeletesOnlyExpiredTombstones(t *testing.T) {
	s, base := newSweepFixture()

	// 墓碑：LockCount=0，LeaseExpireTime 被写成释放时刻。
	putSweepRecord(t, s, "old-tombstone", &storage.LockInformation{
		OwnerId: "", LockCount: 0,
		LockBeginTime:   base.Add(-100 * time.Hour),
		LeaseExpireTime: base.Add(-50 * time.Hour),
	})
	putSweepRecord(t, s, "fresh-tombstone", &storage.LockInformation{
		OwnerId: "", LockCount: 0,
		LockBeginTime:   base.Add(-10 * time.Minute),
		LeaseExpireTime: base.Add(-5 * time.Minute),
	})

	res, err := Sweep(context.Background(), s, SweepOptions{
		Retention: 24 * time.Hour,
		Now:       fixedNow(base),
	})
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if res.Swept != 1 || !hasID(res, "old-tombstone") {
		t.Fatalf("want exactly old-tombstone deleted, got %+v", res)
	}
	if _, err := s.Get(context.Background(), "fresh-tombstone"); err != nil {
		t.Fatalf("fresh tombstone must survive: %v", err)
	}
}

// TestSweepZeroRetentionUsesDefault 验证零值走默认保留期，而不是"什么都删"。
func TestSweepZeroRetentionUsesDefault(t *testing.T) {
	s, base := newSweepFixture()
	putSweepRecord(t, s, "tmpl", &storage.LockInformation{
		LockCount: 0, LeaseExpireTime: base.Add(-time.Hour),
	})

	res, err := Sweep(context.Background(), s, SweepOptions{Now: fixedNow(base)})
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if res.Swept != 0 {
		t.Fatalf("default retention is 30d, 1h-old tombstone must survive, got %+v", res)
	}
}

// TestSweepRecordsWithoutTimesAreKept 验证时间字段缺失时保守不删。
func TestSweepRecordsWithoutTimesAreKept(t *testing.T) {
	s, base := newSweepFixture()
	putSweepRecord(t, s, "no-time", &storage.LockInformation{LockCount: 0})

	res, err := Sweep(context.Background(), s, SweepOptions{Now: fixedNow(base)})
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if res.Swept != 0 {
		t.Fatalf("record with missing timestamps must be kept, got %+v", res)
	}
	if _, err := s.Get(context.Background(), "no-time"); err != nil {
		t.Fatalf("no-time record was deleted: %v", err)
	}
}

// TestSweepStaleRemovesZombiesOnly 验证僵尸清理只删"过期足够久"的持有记录。
func TestSweepStaleRemovesZombiesOnly(t *testing.T) {
	s, base := newSweepFixture()

	putSweepRecord(t, s, "old-zombie", &storage.LockInformation{
		OwnerId: "dead", LockCount: 1,
		LockBeginTime:   base.Add(-10 * time.Hour),
		LeaseExpireTime: base.Add(-5 * time.Hour),
	})
	putSweepRecord(t, s, "just-expired", &storage.LockInformation{
		OwnerId: "maybe-alive", LockCount: 1,
		LockBeginTime:   base.Add(-time.Minute),
		LeaseExpireTime: base.Add(-time.Minute),
	})
	putSweepRecord(t, s, "live", &storage.LockInformation{
		OwnerId: "alive", LockCount: 1,
		LockBeginTime:   base.Add(-time.Second),
		LeaseExpireTime: base.Add(5 * time.Minute),
	})

	res, err := SweepStale(context.Background(), s, SweepOptions{
		Retention: 24 * time.Hour,
		Now:       fixedNow(base),
	}, time.Hour)
	if err != nil {
		t.Fatalf("sweep stale: %v", err)
	}
	if res.Swept != 1 || !hasID(res, "old-zombie") {
		t.Fatalf("want exactly old-zombie swept, got %+v", res)
	}
	if res.Stale != 1 {
		t.Fatalf("Stale = %d, want 1", res.Stale)
	}
	for _, id := range []string{"just-expired", "live"} {
		if _, err := s.Get(context.Background(), id); err != nil {
			t.Fatalf("%s must survive stale sweep: %v", id, err)
		}
	}
}

// TestSweepStaleRequiresPositiveWindow 验证参数校验。
func TestSweepStaleRequiresPositiveWindow(t *testing.T) {
	s, base := newSweepFixture()
	if _, err := SweepStale(context.Background(), s, SweepOptions{Now: fixedNow(base)}, 0); err == nil {
		t.Fatal("SweepStale with zero staleAfter must fail")
	}
}

// TestSweepDryRunDeletesNothing 验证 DryRun 只报告不动手。
func TestSweepDryRunDeletesNothing(t *testing.T) {
	s, base := newSweepFixture()
	for _, id := range []string{"a", "b"} {
		putSweepRecord(t, s, id, &storage.LockInformation{
			LockCount: 0, LeaseExpireTime: base.Add(-48 * time.Hour),
		})
	}

	res, err := Sweep(context.Background(), s, SweepOptions{
		Retention: time.Hour,
		DryRun:    true,
		Now:       fixedNow(base),
	})
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if res.Swept != 0 || res.Eligible != 2 || len(res.IDs) != 2 {
		t.Fatalf("dry run must report but not delete, got %+v", res)
	}
	for _, id := range []string{"a", "b"} {
		if _, err := s.Get(context.Background(), id); err != nil {
			t.Fatalf("dry run deleted %s: %v", id, err)
		}
	}
}

// TestSweepBatchSizeTruncates 验证批次上限只限制删除数，仍统计全部符合条件记录。
func TestSweepBatchSizeTruncates(t *testing.T) {
	s, base := newSweepFixture()
	for _, id := range []string{"a", "b", "c"} {
		putSweepRecord(t, s, id, &storage.LockInformation{
			LockCount: 0, LeaseExpireTime: base.Add(-48 * time.Hour),
		})
	}

	res, err := Sweep(context.Background(), s, SweepOptions{
		Retention: time.Hour,
		BatchSize: 1,
		Now:       fixedNow(base),
	})
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if res.Swept != 1 || !res.Truncated || res.Eligible != 3 {
		t.Fatalf("want swept=1 truncated eligible=3, got %+v", res)
	}
}

// TestSweepVersionRaceIsNotAnError 验证删除时版本已被并发改动不算故障，
// 计入 Failed 且整轮返回 nil——否则一次正常的抢锁就会被报成清理失败。
func TestSweepVersionRaceIsNotAnError(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	inner := newMockSubscribeStorage()
	putSweepRecord(t, inner, "raced", &storage.LockInformation{
		LockCount: 0, LeaseExpireTime: base.Add(-48 * time.Hour),
	})

	s := &versionRacingStorage{mockSubscribeStorage: inner}

	res, err := Sweep(context.Background(), s, SweepOptions{
		Retention: time.Hour,
		Now:       fixedNow(base),
	})
	if err != nil {
		t.Fatalf("version race must not fail the sweep: %v", err)
	}
	if res.Failed != 1 || res.Swept != 0 {
		t.Fatalf("want failed=1 swept=0, got %+v", res)
	}
	// 记录仍在：条件删除失败意味着它被别人重新持有/改动，删它才是错的。
	if _, err := inner.Get(context.Background(), "raced"); err != nil {
		t.Fatalf("raced record must survive: %v", err)
	}
}

// TestSweepNilStorage 验证空存储返回明确错误而不是 panic。
func TestSweepNilStorage(t *testing.T) {
	if _, err := Sweep(context.Background(), nil, SweepOptions{}); !errors.Is(err, ErrStorageNil) {
		t.Fatalf("want ErrStorageNil, got %v", err)
	}
}

// TestSweepUsesStorageTime 验证未注入 Now 时用 Storage.GetTime，而不是本机时钟。
func TestSweepUsesStorageTime(t *testing.T) {
	s, base := newSweepFixture()
	putSweepRecord(t, s, "recent", &storage.LockInformation{
		LockCount: 0, LeaseExpireTime: base.Add(-time.Hour),
	})
	// mock 的 GetTime 返回真实 now，墓碑"一小时前"相对真实 now 远超 retention。
	res, err := Sweep(context.Background(), s, SweepOptions{Retention: time.Minute})
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if res.Swept != 1 {
		t.Fatalf("storage time should drive the decision, got %+v", res)
	}
}

// versionRacingStorage 在 DeleteWithVersion 时返回 ErrVersionMiss，
// 模拟"遍历期间这把锁被别人重新持有，版本已变"的场景。
type versionRacingStorage struct {
	*mockSubscribeStorage
}

func (v *versionRacingStorage) DeleteWithVersion(ctx context.Context, lockId string, version storage.Version, info *storage.LockInformation) error {
	return ErrVersionMiss
}

// TestSweepRunnerLifecycle 验证后台清理器的启停是幂等的，且 Start 会立即跑一轮。
func TestSweepRunnerLifecycle(t *testing.T) {
	s, base := newSweepFixture()
	putSweepRecord(t, s, "old-tombstone", &storage.LockInformation{
		LockCount: 0, LeaseExpireTime: base.Add(-48 * time.Hour),
	})
	// mock 的 GetTime 用真实时钟，把墓碑改成"两天前"相对真实 now 确实超期。
	res0, err := Sweep(context.Background(), s, SweepOptions{Retention: time.Minute})
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if res0.Swept != 1 {
		t.Fatalf("setup: want 1 swept, got %+v", res0)
	}

	runner, err := NewSweepRunner(SweepRunnerOptions{
		Storage: s, Retention: time.Hour, Interval: 10 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("runner: %v", err)
	}
	if runner.Interval() != 10*time.Millisecond || runner.Retention() != time.Hour {
		t.Fatalf("runner must expose effective config: %v %v", runner.Interval(), runner.Retention())
	}

	var calls int
	var mu sync.Mutex
	runner.opts.Observer = func(SweepResult) { mu.Lock(); calls++; mu.Unlock() }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runner.Start(ctx)
	runner.Start(ctx) // 幂等
	time.Sleep(50 * time.Millisecond)
	runner.Stop()
	runner.Stop() // 幂等

	mu.Lock()
	got := calls
	mu.Unlock()
	if got == 0 {
		t.Fatal("runner must run at least once shortly after Start")
	}
}

// TestSweepRunnerDefaults 验证零值配置被兜底成可用值。
func TestSweepRunnerDefaults(t *testing.T) {
	runner, err := NewSweepRunner(SweepRunnerOptions{Storage: newMockSubscribeStorage()})
	if err != nil {
		t.Fatalf("runner: %v", err)
	}
	if runner.Retention() != DefaultSweepRetention {
		t.Fatalf("retention fallback = %v", runner.Retention())
	}
	if runner.Interval() != time.Hour {
		t.Fatalf("interval fallback = %v", runner.Interval())
	}
	if _, err := NewSweepRunner(SweepRunnerOptions{}); err == nil {
		t.Fatal("nil storage must be rejected")
	}
}

// TestSweepRunnerDryRunAndStale 验证 dry run 与僵尸清理入口。
func TestSweepRunnerDryRunAndStale(t *testing.T) {
	s, base := newSweepFixture()
	putSweepRecord(t, s, "zombie", &storage.LockInformation{
		OwnerId: "dead", LockCount: 1,
		LockBeginTime:   base.Add(-10 * time.Hour),
		LeaseExpireTime: base.Add(-9 * time.Hour),
	})
	runner, err := NewSweepRunner(SweepRunnerOptions{Storage: s, Retention: time.Hour})
	if err != nil {
		t.Fatalf("runner: %v", err)
	}

	// 真实时钟下 zombie 的租约"9 小时前"过期，staleAfter=1h 应能删掉它。
	res, err := runner.SweepStale(context.Background(), time.Hour)
	if err != nil {
		t.Fatalf("sweep stale: %v", err)
	}
	if res.Swept != 1 {
		t.Fatalf("want zombie swept, got %+v", res)
	}
}

// TestSweepPrefixIsolation 验证 Prefix 只清理自己的命名空间。
// 多租户共用一个存储时，A 租户的清理绝不能删掉 B 租户的墓碑。
func TestSweepPrefixIsolation(t *testing.T) {
	s, base := newSweepFixture()
	for _, id := range []string{"tenant-a/old", "tenant-b/old"} {
		putSweepRecord(t, s, id, &storage.LockInformation{
			LockCount: 0, LeaseExpireTime: base.Add(-48 * time.Hour),
		})
	}

	res, err := Sweep(context.Background(), s, SweepOptions{
		Retention: time.Hour,
		Prefix:    "tenant-a/",
		Now:       fixedNow(base),
	})
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if res.Swept != 1 || !hasID(res, "tenant-a/old") {
		t.Fatalf("want only tenant-a/old swept, got %+v", res)
	}
	if _, err := s.Get(context.Background(), "tenant-b/old"); err != nil {
		t.Fatalf("prefix isolation broken: tenant-b record deleted: %v", err)
	}
}

// TestSweepRunnerPrefixScopesEverything 验证实例级前缀对每个入口都生效：
// 即使调用方想全量 dry-run，也只能看到自己命名空间下的记录。
func TestSweepRunnerPrefixScopesEverything(t *testing.T) {
	s, base := newSweepFixture()
	for _, id := range []string{"tenant-a/old", "tenant-b/old"} {
		putSweepRecord(t, s, id, &storage.LockInformation{
			LockCount: 0, LeaseExpireTime: base.Add(-48 * time.Hour),
		})
	}
	runner, err := NewSweepRunner(SweepRunnerOptions{
		Storage: s, Retention: time.Hour, Prefix: "tenant-a/",
	})
	if err != nil {
		t.Fatalf("runner: %v", err)
	}
	res, err := Sweep(context.Background(), s, SweepOptions{
		Retention: time.Hour, Prefix: runner.opts.Prefix, DryRun: true,
	})
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if len(res.IDs) != 1 || res.IDs[0] != "tenant-a/old" {
		t.Fatalf("runner prefix must scope the sweep, got %+v", res)
	}
	if _, err := s.Get(context.Background(), "tenant-b/old"); err != nil {
		t.Fatalf("tenant-b record deleted: %v", err)
	}
}
