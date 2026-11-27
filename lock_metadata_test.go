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
