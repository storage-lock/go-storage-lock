# Renew 无重试上限与 Inspect 浅拷贝（T2）

> 2027-01-02 · 类别 ops · 关联任务 T2 · 影响仓 `go-storage-lock`

## 结论

两个独立缺陷：

1. **`Renew` 的版本冲突重试没有上限。** 一旦存储侧持续返回 `ErrVersionMiss`
   （典型场景：抢锁方高频刷新导致版本反复跳变），`Renew` 会无限重试，
   只能靠外部 `ctx` 超时兜底；更糟的是，持有权丢失后循环也不会自己收敛。
2. **`Inspect` 返回的是内部记录的浅拷贝。** 调用方拿到 `*LockInformation` 后
   改写 `Extra` / `ReadOwners`，会直接污染锁对象自己的内存状态。

## 修复

### Renew（`storage_lock_lease.go`）

外层重试循环加计数上限 `maxRenewVersionMissRetries = 30`（`:153-156`），
超限返回 `fmt.Errorf("%w: renew failed after %d version conflicts", ErrVersionMiss, misses)`，
把无法收敛的冲突显式暴露给调用方，而不是静默挂死。

每轮重试之间先检查 `lostChannel()`：持有权已丢失立即返回 `ErrLockLost`（`:129-140`），
不再做无意义的重试。`ctx` 取消时也先确认是否已经丢锁（`select` 非阻塞探测），
让 `ErrLockLost` 优先于 `context.Canceled`，语义更准确。

### Inspect

`Inspect` 改为 `Information: *cloneLockInformation(info)`（`:46`），深拷贝
`ReadOwners` 与 `Extra`，返回真正的快照。

## 验证

`renew_bounded_test.go` 三条用例：

- `TestRenewRejectsUnboundedVersionMiss`：`versionMissAlways=true` 时，
  修复前靠 10s `ctx` 截止兜底失败，修复后 0.075s 内返回 `ErrVersionMiss`；
- `TestRenewStopsRetryingAfterHoldLost`：持有丢失后，修复前仍卡在 1 小时的重试间隔，
  修复后立即返回 `ErrLockLost`；
- `TestInspectSnapshotIsolation`：快照里的 `Extra` / `ReadOwners` 与内部状态不共享底层 map。

全量回归 `ok 92.018s`，`-race` `ok 83.787s`。

## 备注（测试可证伪性）

`TestInspectSnapshotIsolation` 无法用「回退到浅拷贝仍回退失败」来反证：mock 存储的
`Get` 每次 JSON 反序列化都会产出新 map，调用方污染不会回流到存储侧。用例锁住的是
返回结构与深拷贝意图，真正的对抗性验证需要真实共享内存状态的后端。
