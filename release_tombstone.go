package storage_lock

import (
	"time"

	storage "github.com/storage-lock/go-storage"
)

// buildReleaseTombstone 构造一条"已释放"的墓碑记录（LockCount=0）。
//
// 墓碑只回答"谁在处理"已经结束，不回答"这条记录保护什么"：排队登记（Waiters）、
// 写意图与业务元数据（Extra）属于记录所保护的对象而不是当前持有者，换人和回滚时
// 必须原样保留——否则等待者被静默从队首抹掉、队列/任务元素凭空消失。
// 反过来，读者归属（ReadOwners）属于前一个持有者，必须清空。
//
// 所有释放/回滚路径都走这里，避免各自拼字段导致某一处漏掉某个字段。
func buildReleaseTombstone(info *storage.LockInformation, version storage.Version, expireAt time.Time) *storage.LockInformation {
	return &storage.LockInformation{
		LockId:           info.LockId,
		Version:          version,
		LockCount:        0,
		LockBeginTime:    info.LockBeginTime,
		LeaseExpireTime:  expireAt,
		ReadLock:         info.ReadLock,
		Waiters:          append([]storage.LockWaiter(nil), info.Waiters...),
		WriteIntentOwner: info.WriteIntentOwner,
		WriteIntentSince: info.WriteIntentSince,
		Extra:            cloneMetadata(info.Extra),
	}
}
