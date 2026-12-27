package storage_lock

import (
	"context"
	"fmt"
	"time"

	"github.com/golang-infrastructure/go-iterator"
	go_storage "github.com/storage-lock/go-storage"
)

// ListLocks 列出所有锁的信息。
// 支持按前缀过滤、按状态过滤。
// 注意：底层存储必须实现 Storage.List() 方法。
func ListLocks(ctx context.Context, storage go_storage.Storage, prefix string) (iterator.Iterator[*go_storage.LockInformation], error) {
	if storage == nil {
		return nil, ErrStorageNil
	}

	// 直接调用 Storage 的 List 方法
	iter, err := storage.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list locks: %w", err)
	}

	// 如果指定了前缀，进行过滤
	if prefix != "" {
		return &prefixFilterIterator{iter: iter, prefix: prefix}, nil
	}

	return iter, nil
}

// prefixFilterIterator 按前缀过滤的迭代器包装
type prefixFilterIterator struct {
	iter   iterator.Iterator[*go_storage.LockInformation]
	prefix string
}

func (p *prefixFilterIterator) Next() bool {
	for p.iter.Next() {
		info := p.iter.Value()
		if info != nil && len(info.LockId) >= len(p.prefix) && info.LockId[:len(p.prefix)] == p.prefix {
			return true
		}
	}
	return false
}

func (p *prefixFilterIterator) Value() *go_storage.LockInformation {
	return p.iter.Value()
}

// ListHeldLocks 列出当前被有效持有的锁。
//
// 判定一条记录是否仍被持有，要把记录里的 LeaseExpireTime 与"当前时刻"比较。
// 这个当前时刻必须来自存储（Storage.GetTime），不能用本机 time.Now：
// 记录里的时间是由持有者的写入路径按统一时间源写进去的，多机部署下本机时钟
// 可能领先或落后几个小时，用本机时钟会把仍有效的锁判成过期、把早已过期的锁
// 判成仍持有，进而让监控/管理面读到错误的在锁数量。
//
// 存储读不到时间时返回错误（包装 ErrQueryClockUnavailable），不退回本机时钟：
// 一次读不到时间不应悄悄引入一次时钟偏移。
func ListHeldLocks(ctx context.Context, storage go_storage.Storage, prefix string) (iterator.Iterator[*go_storage.LockInformation], error) {
	iter, err := ListLocks(ctx, storage, prefix)
	if err != nil {
		return nil, err
	}

	now, err := queryTime(ctx, storage)
	if err != nil {
		return nil, err
	}

	return &heldFilterIterator{iter: iter, now: now}, nil
}

// queryTime 取判读锁状态用的当前时刻。
// 与核心锁一致：Storage 自身的时钟是唯一基准，这里不允许调用方注入 TimeProvider 覆盖，
// 否则"同一批记录用不同时间源判读"的问题会重新出现。
func queryTime(ctx context.Context, storage go_storage.Storage) (time.Time, error) {
	now, err := storage.GetTime(ctx)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: %w", ErrQueryClockUnavailable, err)
	}
	if now.IsZero() {
		// 零值时间不是"有效的当前时刻"：用它比较会把所有记录判成过期。
		return time.Time{}, fmt.Errorf("%w: storage %s returned zero time", ErrQueryClockUnavailable, storage.GetName())
	}
	return now, nil
}

// heldFilterIterator 过滤出被持有的锁。
// now 是调用 ListHeldLocks 时从存储读到的时间，整次迭代共用同一个基准，
// 避免迭代过程中时间推进导致同一条记录被前后判读不一致。
type heldFilterIterator struct {
	iter iterator.Iterator[*go_storage.LockInformation]
	now  time.Time
}

func (h *heldFilterIterator) Next() bool {
	for h.iter.Next() {
		info := h.iter.Value()
		if info != nil && info.LockCount > 0 && h.now.Before(info.LeaseExpireTime) {
			return true
		}
	}
	return false
}

func (h *heldFilterIterator) Value() *go_storage.LockInformation {
	return h.iter.Value()
}

// CountLocks 统计当前仍被持有的锁数量，与 ListHeldLocks 列出的条数一致。
func CountLocks(ctx context.Context, storage go_storage.Storage, prefix string) (int, error) {
	iter, err := ListHeldLocks(ctx, storage, prefix)
	if err != nil {
		return 0, err
	}

	count := 0
	for iter.Next() {
		count++
	}
	return count, nil
}
