package storage_lock

import (
	"context"
	"testing"
	"time"

	storage "github.com/storage-lock/go-storage"
	"github.com/stretchr/testify/require"
)

// noConditionalDeleteStorage 模拟对象存储族：有 CAS（条件写），但没有条件删除。
// DeleteWithVersion 故意实现成"读-比对-无条件删"——这正是 S3/OSS/BOS 的实现方式，
// 也是不能把它当成可靠清理手段的原因。
type noConditionalDeleteStorage struct {
	*mockSubscribeStorage
}

func (x *noConditionalDeleteStorage) Capabilities() []storage.StorageCapability {
	all := x.mockSubscribeStorage.Capabilities()
	caps := make([]storage.StorageCapability, 0, len(all))
	for _, c := range all {
		if c == storage.CapabilityAtomicDelete {
			continue
		}
		caps = append(caps, c)
	}
	return caps
}

func TestSweepDegradesToCassWhenAtomicDeleteUnsupported(t *testing.T) {
	ctx := context.Background()
	base := newMockSubscribeStorage()
	require.NoError(t, base.Init(ctx))
	store := &noConditionalDeleteStorage{mockSubscribeStorage: base}

	require.False(t, storage.HasCapability(store, storage.CapabilityAtomicDelete), "测试前提：该存储不声明条件删除")

	now := time.Now()
	// 一条足够老的墓碑
	require.NoError(t, base.CreateWithVersion(ctx, "old-tomb", 7, &storage.LockInformation{
		LockId:          "old-tomb",
		Version:         7,
		LockCount:       0,
		LockBeginTime:   now.Add(-48 * time.Hour),
		LeaseExpireTime: now.Add(-48 * time.Hour),
		Extra:           map[string]string{"queue-payload": "keep-me"},
	}))

	// 一条仍被持有的记录：绝不能被动
	require.NoError(t, base.CreateWithVersion(ctx, "held", 3, &storage.LockInformation{
		LockId:          "held",
		Version:         3,
		LockCount:       1,
		OwnerId:         "alive",
		LockBeginTime:   now,
		LeaseExpireTime: now.Add(time.Hour),
	}))

	res, err := Sweep(ctx, store, SweepOptions{Retention: time.Hour})
	require.NoError(t, err)
	require.Equal(t, 1, res.Eligible)
	// 不能物理删除：那类后端的无条件删会在读与删之间误删已被重新持有的记录
	require.Zero(t, res.Swept, "不支持条件删除的后端不得走物理删除")
	require.Equal(t, 1, res.MarkedForCleanup)

	got, err := base.Get(ctx, "old-tomb")
	require.NoError(t, err)
	info, err := storage.LockInformationFromJsonString(got)
	require.NoError(t, err)
	require.Equal(t, storage.Version(8), info.Version, "降级清理必须走 CAS 改写并把版本 +1")
	require.Equal(t, 0, info.LockCount)
	require.Equal(t, "keep-me", info.Extra["queue-payload"], "清理不能抹掉记录里的业务元数据")
	require.NotEmpty(t, info.Extra[sweepCleanedMarkerKey], "必须留下清理标记，供下一轮跳过")

	// 第二轮：已经标记过，不再重复处理
	res2, err := Sweep(ctx, store, SweepOptions{Retention: time.Hour})
	require.NoError(t, err)
	require.Zero(t, res2.Eligible, "已清理墓碑不应在下一轮被再次处理")

	// 被持有的记录原样还在
	raw, err := base.Get(ctx, "held")
	require.NoError(t, err)
	held, err := storage.LockInformationFromJsonString(raw)
	require.NoError(t, err)
	require.Equal(t, 1, held.LockCount)
	require.Equal(t, "alive", held.OwnerId)
}
