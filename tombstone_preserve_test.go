package storage_lock

import (
	"context"
	"testing"
	"time"

	storage "github.com/storage-lock/go-storage"
	"github.com/stretchr/testify/require"
)

// storedInfo 读取存储里的锁记录并按当前版本反序列化，避免读取到过期的版本号。
func storedInfo(t *testing.T, store *mockSubscribeStorage, lockId string) *storage.LockInformation {
	t.Helper()
	ctx := context.Background()
	raw, err := store.Get(ctx, lockId)
	require.NoError(t, err)
	info, err := storage.LockInformationFromJsonString(raw)
	require.NoError(t, err)
	return info
}

// TestTombstonePreserveRunlockReleaseKeepsWaitersAndExtra 验证读锁释放写成墓碑时，
// 排队登记与调用方元数据（Extra）不会被清空：队列/元数据属于记录所保护的业务对象，
// 而不是某个持有者，换人时必须保留，否则其他等待者会从队首消失、绑定在锁上的元数据丢失。
func TestTombstonePreserveRunlockReleaseKeepsWaitersAndExtra(t *testing.T) {
	ctx := context.Background()
	store := newMockSubscribeStorage()
	require.NoError(t, store.Init(ctx))

	lock, err := NewStorageLockWithOptions(store, testOptions("tomb-runlock"))
	require.NoError(t, err)
	require.NoError(t, lock.Lock(ctx, "reader"))

	info, err := lock.getLockInformation(ctx, lock.operationEvent("reader"), "tomb-runlock")
	require.NoError(t, err)
	now, err := store.GetTime(ctx)
	require.NoError(t, err)
	info.ReadLock = true
	info.ReadOwners = map[string]int{"reader": 1}
	info.Waiters = []storage.LockWaiter{{OwnerId: "writer-1"}, {OwnerId: "writer-2"}}
	info.WriteIntentOwner = "writer-1"
	info.WriteIntentSince = now
	info.Extra = map[string]string{"payload": "kept"}
	require.NoError(t, store.UpdateWithVersion(ctx, "tomb-runlock", info.Version, info.Version+1, info))

	require.NoError(t, lock.RUnLock(ctx, "reader"))

	got := storedInfo(t, store, "tomb-runlock")
	require.Equal(t, 0, got.LockCount, "释放后应收敛为墓碑")
	require.Len(t, got.Waiters, 2, "墓碑必须保留等待队列，否则其它等待者被静默丢弃：%+v", got)
	require.Equal(t, "kept", got.Extra["payload"], "墓碑必须保留 Extra 元数据")
	require.Equal(t, "writer-1", got.WriteIntentOwner, "墓碑必须保留写意图")
}

// TestTombstonePreserveRollbackKeepsWaitersAndExtra 验证看门狗创建失败触发的 lockRollback
// 写墓碑时，同样保留 Waiters / 写意图 / Extra（回滚不应抹掉别人的排队登记），
// 同时不得把前一个持有者的读者归属带进墓碑。
func TestTombstonePreserveRollbackKeepsWaitersAndExtra(t *testing.T) {
	ctx := context.Background()
	store := newMockSubscribeStorage()
	require.NoError(t, store.Init(ctx))

	lock, err := NewStorageLockWithOptions(store, testOptions("tomb-rollback"))
	require.NoError(t, err)
	require.NoError(t, lock.Lock(ctx, "owner"))

	info, err := lock.getLockInformation(ctx, lock.operationEvent("owner"), "tomb-rollback")
	require.NoError(t, err)
	now, err := store.GetTime(ctx)
	require.NoError(t, err)
	info.ReadOwners = map[string]int{"owner": 1}
	info.Waiters = []storage.LockWaiter{{OwnerId: "next"}}
	info.WriteIntentOwner = "next"
	info.WriteIntentSince = now
	info.Extra = map[string]string{"payload": "kept"}
	require.NoError(t, store.UpdateWithVersion(ctx, "tomb-rollback", info.Version, info.Version+1, info))

	lock.lockRollback(ctx, lock.operationEvent("owner"), "tomb-rollback", "owner", info)

	got := storedInfo(t, store, "tomb-rollback")
	require.Equal(t, 0, got.LockCount)
	require.Len(t, got.Waiters, 1, "回滚墓碑必须保留等待队列：%+v", got)
	require.Equal(t, "kept", got.Extra["payload"], "回滚墓碑必须保留 Extra")
	require.Equal(t, "next", got.WriteIntentOwner, "回滚墓碑必须保留写意图")
	require.Empty(t, got.ReadOwners, "墓碑不能保留前持有者的读者归属")
}

// TestTombstonePreserveQueueSurvivesHolderRollback 端到端：队列登记写在 Extra 里，
// 持锁者在看门狗启动失败后回滚，排队元素必须仍然可被下一个消费者领取。
func TestTombstonePreserveQueueSurvivesHolderRollback(t *testing.T) {
	ctx := context.Background()
	store := newMockSubscribeStorage()
	require.NoError(t, store.Init(ctx))

	lock, err := NewStorageLockWithOptions(store, testOptions("tomb-queue"))
	require.NoError(t, err)
	require.NoError(t, lock.Lock(ctx, "consumer"))

	info, err := lock.getLockInformation(ctx, lock.operationEvent("consumer"), "tomb-queue")
	require.NoError(t, err)
	info.Extra = map[string]string{"queue-payload": "job-1"}
	require.NoError(t, store.UpdateWithVersion(ctx, "tomb-queue", info.Version, info.Version+1, info))

	lock.lockRollback(ctx, lock.operationEvent("consumer"), "tomb-queue", "consumer", info)

	got := storedInfo(t, store, "tomb-queue")
	require.Equal(t, "job-1", got.Extra["queue-payload"], "回滚后队列元素必须留在记录上，否则消息凭空消失")
	require.Zero(t, got.LockCount)
	_ = time.Now
}
