package storage_lock

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/storage-lock/go-storage"
)

// fixedClockStorage 是一个时间可固定的内存存储。
// 它模拟"多机部署里只有存储所在的那台机器知道正确时间"：
// 记录里的 LeaseExpireTime 全部由存储时间写入，判定可见性时也必须用同一个时间源。
type fixedClockStorage struct {
	*mockSubscribeStorage
	now time.Time
}

func newFixedClockStorage(now time.Time) *fixedClockStorage {
	return &fixedClockStorage{mockSubscribeStorage: newMockSubscribeStorage(), now: now}
}

// GetTime 返回固定的存储时间，故意与本机时钟不一致。
func (s *fixedClockStorage) GetTime(context.Context) (time.Time, error) { return s.now, nil }

// seed 直接往内存里放一条记录，绕开 StorageLock 的写入路径，
// 从而让"记录内容是存储时间写的"与"判读用本机时钟"这两件事被隔离开。
func (s *fixedClockStorage) seed(lockID string, lockCount int, leaseExpire time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[lockID] = &storage.LockInformation{
		LockId:          lockID,
		OwnerId:         "owner",
		Version:         1,
		LockCount:       lockCount,
		LockBeginTime:   s.now,
		LeaseExpireTime: leaseExpire,
	}
}

func collectHeldIDs(t *testing.T, store storage.Storage, prefix string) (map[string]bool, error) {
	t.Helper()
	iter, err := ListHeldLocks(context.Background(), store, prefix)
	if err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for iter.Next() {
		if info := iter.Value(); info != nil {
			ids[info.LockId] = true
		}
	}
	return ids, nil
}

// TestListHeldLocksUsesStorageClock 是本轮的复现用例。
// 两条子用例都把存储时间固定在本机时钟不可能到达的位置：
//   - 存储时间在 2100 年：租约 2050 年的记录早已过期，却被本机时钟判成"仍持有"；
//   - 存储时间在 2000 年：租约 2000-01-02 的记录仍然有效，却被本机时钟判成"已过期"。
//
// 修复前这两条子用例都会失败；修复后判定只取决于存储时间。
func TestListHeldLocksUsesStorageClock(t *testing.T) {
	ctx := context.Background()

	t.Run("storage clock ahead of host drops expired records", func(t *testing.T) {
		store := newFixedClockStorage(time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC))
		store.seed("held", 1, time.Date(2100, 6, 1, 0, 0, 0, 0, time.UTC))
		store.seed("expired", 1, time.Date(2050, 1, 1, 0, 0, 0, 0, time.UTC))
		store.seed("tombstone", 0, time.Date(2100, 6, 1, 0, 0, 0, 0, time.UTC))

		ids, err := collectHeldIDs(t, store, "")
		if err != nil {
			t.Fatalf("ListHeldLocks: %v", err)
		}
		if !ids["held"] {
			t.Errorf("held record missing: %v", ids)
		}
		if ids["expired"] {
			t.Errorf("record expired by storage clock was reported as held: %v", ids)
		}
		if ids["tombstone"] {
			t.Errorf("LockCount=0 record was reported as held: %v", ids)
		}

		count, err := CountLocks(ctx, store, "")
		if err != nil {
			t.Fatalf("CountLocks: %v", err)
		}
		if count != 1 {
			t.Errorf("CountLocks = %d, want 1", count)
		}
	})

	t.Run("host clock ahead of storage keeps valid records", func(t *testing.T) {
		store := newFixedClockStorage(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC))
		store.seed("still-valid", 1, time.Date(2000, 1, 2, 0, 0, 0, 0, time.UTC))

		ids, err := collectHeldIDs(t, store, "still-")
		if err != nil {
			t.Fatalf("ListHeldLocks: %v", err)
		}
		if !ids["still-valid"] {
			t.Errorf("record valid by storage clock was reported as expired: %v", ids)
		}
	})
}

// mockStorageWithList 在 lock_query_iterator_test.go 里定义；
// clockedListStorage 在它外面再加一层可替换的 GetTime，用于验证时间源失败时的行为。
type clockedListStorage struct {
	*mockStorageWithList
	getTimeFunc func(context.Context) (time.Time, error)
}

func (s *clockedListStorage) GetTime(ctx context.Context) (time.Time, error) {
	if s.getTimeFunc != nil {
		return s.getTimeFunc(ctx)
	}
	return s.mockStorageWithList.GetTime(ctx)
}

// TestListHeldLocksReportsClockFailure 证明时间源读不到时不会悄悄退回本机时钟，
// 而是把错误交给调用方——否则多机时钟偏移又会被这一层重新引入。
func TestListHeldLocksReportsClockFailure(t *testing.T) {
	base := &mockStorageWithList{mockSubscribeStorage: newMockSubscribeStorage()}
	store := &clockedListStorage{
		mockStorageWithList: base,
		getTimeFunc: func(context.Context) (time.Time, error) {
			return time.Time{}, errors.New("clock unavailable")
		},
	}
	_, err := ListHeldLocks(context.Background(), store, "")
	if err == nil {
		t.Fatal("ListHeldLocks with broken clock returned no error")
	}
	if _, err := CountLocks(context.Background(), store, ""); err == nil {
		t.Fatal("CountLocks with broken clock returned no error")
	}
}
