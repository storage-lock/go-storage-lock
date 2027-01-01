# 墓碑丢失排队登记与 Extra 元数据（T1）

> 2027-01-02 · 类别 ops · 关联任务 T1 · 影响仓 `go-storage-lock`

## 结论

释放锁与回滚加锁时写的墓碑记录（`LockCount=0`）此前是手工拼的 7 个字段，
把原记录里的 `Waiters`（公平队列登记）和 `Extra`（业务元数据）一起丢了。
进阶表现为：排队中的 waiter 凭空消失、业务方挂在锁上的元数据原地蒸发。
现在改为统一走 `buildReleaseTombstone`，墓碑从原记录派生并保留这两类字段。

## 复现（修复前）

三条回归用例最初全部失败：

- `TestTombstonePreserveRunlockReleaseKeepsWaitersAndExtra`：`Runlock` 后墓碑 `Extra` 为空；
- `TestTombstonePreserveRollbackKeepsWaitersAndExtra`：回滚后墓碑 `Waiters` 与 `Extra` 都为空；
- `TestTombstonePreserveQueueSurvivesHolderRollback`：持有者回滚后，队列里的 `job-1` 消失。

## 修复

新增 `release_tombstone.go`，`buildReleaseTombstone(info, version, expireAt)` 统一构造墓碑：
逐字段从原记录复制，`Waiters` 显式深拷贝切片，`Extra` 走 `cloneMetadata` 深拷贝
（避免原 map 后续被调用方改写时污染墓碑）。

两个调用点收敛到同一处：

- `storage_lock_lock.go:405`（`lockRollback`，回滚路径）
- `storage_lock_rw.go:307`（`Runlock`，读写锁释放路径）

版本号语义保持不变：共享锁释放传 `version=0`（版本不变，只有引用计数归零），
独占锁释放传递增后的新版本，fencing token 单调性不受影响。

## 验证

- `tombstone_preserve_test.go` 三条用例修复后全 PASS；
- `go test -count=1 ./...` → `ok 92.018s`；`go test -race ./...` → `ok 83.787s`，无 DATA RACE。

## 遗留

墓碑保留 `Waiters` 意味着已释放记录仍可能带着中途退出的 waiter 登记；这部分由
清理路径（`sweep.go`）在保留期结束后回收，见 `2027-01-02-sweep-degrade.md`。
