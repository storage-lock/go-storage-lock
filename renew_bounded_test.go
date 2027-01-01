package storage_lock

import (
	"context"
	"testing"
	"time"

	storage "github.com/storage-lock/go-storage"
	"github.com/stretchr/testify/require"
)

// TestRenewRejectsUnboundedVersionMiss 验证 Renew 在持续的版本冲突下有上限：
// 写入永远返回 ErrVersionMiss 时，必须收敛成一个明确错误，而不是一直重试到调用方 ctx 超时。
// 场景来源：看门狗失联期间多个持有者同时续租，写入可能长时间抢不到版本。
func TestRenewRejectsUnboundedVersionMiss(t *testing.T) {
	ctx := context.Background()
	store := newMockSubscribeStorage()
	require.NoError(t, store.Init(ctx))

	lock, err := NewStorageLockWithOptions(store, NewStorageLockOptionsWithLockId("renew-cap").
		SetLeaseExpireAfter(time.Minute).
		SetLeaseRefreshInterval(10*time.Second).
		SetVersionMissRetryInterval(time.Millisecond).
		SetDisableWatchDog(true))
	require.NoError(t, err)
	require.NoError(t, lock.Lock(ctx, "o1"))

	// 拿到锁之后让所有条件写都失败
	store.mu.Lock()
	store.versionMissAlways = true
	store.mu.Unlock()

	callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	start := time.Now()
	err = lock.Renew(callCtx, "o1")
	require.Error(t, err)
	require.NotErrorIs(t, err, context.DeadlineExceeded, "应由重试上限收敛，而不是靠调用方 ctx 超时兜底")
	require.Less(t, time.Since(start), 9*time.Second)
	require.ErrorIs(t, err, ErrVersionMiss, "重试上限用尽后应把最后一次版本冲突原样交还")
}

// TestRenewStopsRetryingAfterHoldLost 验证持有权已经被看门狗标记为丢失时，
// Renew 必须立即报错，而不是在后台继续为一个自己已经不拥有的锁重试续租。
func TestRenewStopsRetryingAfterHoldLost(t *testing.T) {
	ctx := context.Background()
	store := newMockSubscribeStorage()
	require.NoError(t, store.Init(ctx))

	lock, err := NewStorageLockWithOptions(store, NewStorageLockOptionsWithLockId("renew-lost").
		SetLeaseExpireAfter(time.Minute).
		SetLeaseRefreshInterval(10*time.Second).
		SetVersionMissRetryInterval(time.Hour). // 正常重试间隔很长，只能靠持有丢失逻辑提前返回
		SetDisableWatchDog(true))
	require.NoError(t, err)
	require.NoError(t, lock.Lock(ctx, "loser"))

	// 让版本冲突持续存在
	store.mu.Lock()
	store.versionMissAlways = true
	store.mu.Unlock()

	// 模拟看门狗已经确认持有权丢失
	lock.signalOwnershipLost()

	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	done := make(chan error, 1)
	go func() { done <- lock.Renew(callCtx, "loser") }()

	select {
	case err = <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("Renew 在持有权丢失后仍然卡在重试里")
	}
	require.ErrorIs(t, err, ErrLockLost, "持有权已丢失时必须明确报 ErrLockLost，而不是 ErrVersionMiss/ctx 取消")
}

// TestInspectSnapshotIsolation 验证 Inspect 返回的快照与内部记录完全隔离：
// 调用方改写快照里的 ReadOwners/Extra 不能影响后续 Inspect 的结果。
// 快照会通过 CLI、HTTP API 交给外部调用方，内部 map 一旦和它共享底层存储就是数据竞争。
func TestInspectSnapshotIsolation(t *testing.T) {
	ctx := context.Background()
	store := newMockSubscribeStorage()
	require.NoError(t, store.Init(ctx))

	lock, err := NewStorageLockWithOptions(store, NewStorageLockOptionsWithLockId("inspect-iso").
		SetLeaseExpireAfter(time.Minute).
		SetLeaseRefreshInterval(10*time.Second).
		SetDisableWatchDog(true))
	require.NoError(t, err)
	require.NoError(t, lock.Lock(ctx, "o1"))

	// 先往记录里写入 Extra 与读者归属，确保快照里这两张 map 非空（空 map 的写入在 nil 上会 panic）
	info, err := lock.getLockInformation(ctx, lock.operationEvent("o1"), "inspect-iso")
	require.NoError(t, err)
	info.Extra = map[string]string{"payload": "x"}
	info.ReadOwners = map[string]int{"o1": 1}
	require.NoError(t, store.UpdateWithVersion(ctx, "inspect-iso", info.Version, info.Version+1, info))

	status, err := lock.Inspect(ctx)
	require.NoError(t, err)
	require.NotNil(t, status.Information.Extra)
	require.NotNil(t, status.Information.ReadOwners)
	status.Information.Extra["sneak"] = "1"
	status.Information.ReadOwners["sneak"] = 99
	status.Waiters = append(status.Waiters, storage.LockWaiter{OwnerId: "sneak"})

	fresh, err := lock.Inspect(ctx)
	require.NoError(t, err)
	_, extraLeaked := fresh.Information.Extra["sneak"]
	require.False(t, extraLeaked, "调用方改写快照不应影响内部记录（Extra 共享了底层 map）")
	_, readersLeaked := fresh.Information.ReadOwners["sneak"]
	require.False(t, readersLeaked, "调用方改写快照不应影响内部记录（ReadOwners 共享了底层 map）")
	require.NotContains(t, fresh.Waiters, storage.LockWaiter{OwnerId: "sneak"})
}
