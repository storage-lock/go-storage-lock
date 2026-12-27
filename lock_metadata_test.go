package storage_lock

import (
	"context"
	"testing"
	"time"
)

func newTestMetadataLock(t *testing.T, lockId string) *StorageLockWithMetadata {
	t.Helper()
	options := NewStorageLockOptionsWithLockId(lockId)
	options.LeaseExpireAfter = 3 * time.Second
	options.LeaseRefreshInterval = time.Second
	options.DisableWatchDog = true
	options.VersionMissRetryInterval = time.Millisecond
	lock, err := NewStorageLockWithOptions(newMockSubscribeStorage(), options)
	if err != nil {
		t.Fatal(err)
	}
	return &StorageLockWithMetadata{StorageLock: lock}
}

func TestLockMetadataPersistsAndCopiesExtra(t *testing.T) {
	ctx := context.Background()
	lock := newTestMetadataLock(t, "metadata-lock")

	extra := map[string]string{"taskId": "task-1", "region": "west"}
	metadata := &LockMetadata{Extra: extra}
	if err := lock.LockWithMetadata(ctx, "owner-1", metadata); err != nil {
		t.Fatal(err)
	}
	extra["taskId"] = "mutated-input"

	got, err := lock.GetMetadata(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Extra["taskId"] != "task-1" || got.Extra["region"] != "west" {
		t.Fatalf("persisted metadata = %#v", got.Extra)
	}

	got.Extra["taskId"] = "mutated-output"
	again, err := lock.GetMetadata(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if again.Extra["taskId"] != "task-1" {
		t.Fatalf("returned metadata aliases stored record: %#v", again.Extra)
	}

	if err := lock.UnLock(ctx, "owner-1"); err != nil {
		t.Fatal(err)
	}
}

func TestLockMetadataReentryUpdatesMetadataAndPreservesLease(t *testing.T) {
	ctx := context.Background()
	lock := newTestMetadataLock(t, "metadata-reentry-lock")

	if err := lock.LockWithMetadata(ctx, "owner-1", &LockMetadata{Extra: map[string]string{"revision": "1"}}); err != nil {
		t.Fatal(err)
	}
	if err := lock.LockWithMetadata(ctx, "owner-1", &LockMetadata{Extra: map[string]string{"revision": "2"}}); err != nil {
		t.Fatal(err)
	}

	got, err := lock.GetMetadata(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.LockCount != 2 || got.Extra["revision"] != "2" {
		t.Fatalf("metadata after reentry = %+v", got)
	}

	if err := lock.UnLock(ctx, "owner-1"); err != nil {
		t.Fatal(err)
	}
	got, err = lock.GetMetadata(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.LockCount != 1 || got.Extra["revision"] != "2" {
		t.Fatalf("metadata after one unlock = %+v", got)
	}
	if err := lock.UnLock(ctx, "owner-1"); err != nil {
		t.Fatal(err)
	}
}

func TestLockWithMetadataNilUsesRegularLock(t *testing.T) {
	ctx := context.Background()
	lock := newTestMetadataLock(t, "metadata-nil-lock")
	if err := lock.LockWithMetadata(ctx, "owner-1", nil); err != nil {
		t.Fatal(err)
	}
	got, err := lock.GetMetadata(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Extra != nil {
		t.Fatalf("nil metadata Extra = %#v", got.Extra)
	}
	if err := lock.UnLock(ctx, "owner-1"); err != nil {
		t.Fatal(err)
	}
}

// TestAttachMetadataKeepsCallerLease 锁住一个真实踩过的坑：
// 附加元数据会顺带刷新租约，若用默认选项构造 StorageLockWithMetadata，
// 调用方申请的短租约会被悄悄拉长到默认的 5 分钟。
//
// 这会让"我只锁 10 秒"的 Agent 实际锁 5 分钟：别的 Agent 被多阻塞了 4 分 50 秒，
// 而且没有任何报错。
func TestAttachMetadataKeepsCallerLease(t *testing.T) {
	ctx := context.Background()
	const ttl = 10 * time.Second
	options := NewStorageLockOptionsWithLockId("meta-lease")
	options.LeaseExpireAfter = ttl
	options.DisableWatchDog = true
	options.VersionMissRetryInterval = time.Millisecond

	lm, err := NewStorageLockWithMetadataOptions(newMockSubscribeStorage(), options)
	if err != nil {
		t.Fatal(err)
	}
	owner := "owner-meta"
	if err := lm.Lock(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if err := lm.AttachMetadata(ctx, owner, map[string]string{"task": "42"}); err != nil {
		t.Fatal(err)
	}
	status, err := lm.Inspect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// 允许一点点调度误差，但绝不允许回到默认的 5 分钟。
	if status.RemainingLease > ttl+time.Second {
		t.Fatalf("剩余租约 %v 超过了调用方申请的 %v：元数据写入把 TTL 改掉了", status.RemainingLease, ttl)
	}
	if got := status.Information.Extra["task"]; got != "42" {
		t.Fatalf("元数据未写入，得到 %q", got)
	}
}

// TestMetadataSurvivesExpiryTakeover 锁的 Extra 必须跟着记录走，而不是跟着持有者走。
//
// 场景：A 持有一个带元数据的锁后崩溃，租约到期；B 抢占这条记录。
// 抢占路径（lockExpired）把 OwnerId/租约/重入计数全部重建成 B 的，
// 业务元数据（"这条记录保护的是什么对象"）不能跟着一起被清空，
// 否则 B 拿到锁后无从知道自己在保护什么。
//
// 队列类原语（go-storage-lock-coordination 的 Queue/DelayedQueue）把元素
// 内容放在 Extra 里靠租约交接存活，这条性质是它们正确性的前提。
func TestMetadataSurvivesExpiryTakeover(t *testing.T) {
	ctx := context.Background()
	clock := newMockSubscribeTimeProvider(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC))
	store := newMockSubscribeStorage()
	lockID := "metadata-takeover"
	options := NewStorageLockOptionsWithLockId(lockID).
		SetTimeProvider(clock).
		SetLeaseExpireAfter(3 * time.Second).
		SetDisableWatchDog(true).
		SetVersionMissRetryInterval(time.Millisecond)

	holder, err := NewStorageLockWithOptions(store, options)
	if err != nil {
		t.Fatal(err)
	}
	wrapped := &StorageLockWithMetadata{StorageLock: holder}
	if err := wrapped.LockWithMetadata(ctx, "owner-a", &LockMetadata{Extra: map[string]string{"payload": "job-42"}}); err != nil {
		t.Fatal(err)
	}

	// owner-a 崩溃：不释放，时钟走过租约。
	clock.Advance(4 * time.Second)

	taker, err := NewStorageLockWithOptions(store, options)
	if err != nil {
		t.Fatal(err)
	}
	if err := taker.Lock(ctx, "owner-b"); err != nil {
		t.Fatal(err)
	}
	status, err := taker.Inspect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if status.Information.OwnerId != "owner-b" {
		t.Fatalf("takeover owner = %q", status.Information.OwnerId)
	}
	if got := status.Information.Extra["payload"]; got != "job-42" {
		t.Fatalf("takeover 丢掉了 Extra[payload]，得到 %q（记录 %#v）", got, status.Information.Extra)
	}
	if err := taker.UnLock(ctx, "owner-b"); err != nil {
		t.Fatal(err)
	}
}
