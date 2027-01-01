# Changelog

## 未发布

### 修复

- **墓碑不再丢弃排队登记与 `Extra` 元数据**（`release_tombstone.go`）。`lockRollback` 与
  `runlockRelease` 各自拼装墓碑，都漏了记录上不属于本次持有者的字段：前者丢掉
  `Waiters`/`WriteIntentOwner`/`WriteIntentSince`/`Extra`，后者丢掉 `Extra`。看门狗启动
  失败回滚或读锁释放之后，**别人的排队登记被静默抹掉**，队列元素随 `Extra` 一起消失。
  现在统一走 `buildReleaseTombstone`，保留 `Waiters`、写意图与 `Extra`（深拷贝），只清空
  `ReadOwners`。回归用例 `TestReleaseTombstoneKeepsWaitersAndExtra` 等在修复前失败。
- **`Renew` 版本冲突不再无限重试**（`storage_lock.go`）。持续 `ErrVersionMiss` 时原先没有
  上限，只能靠调用方 `ctx` 超时兜底；现在重试 30 次后返回带上下文的 `ErrVersionMiss`，
  并在每轮检查 held-lost 信号，持有权已丢失时直接报 `ErrLockLost`，不再为一个不属于自己的
  锁续租。
- **`Inspect` 返回深拷贝快照**（`storage_lock.go`）。原先直接拷贝结构体，`ReadOwners`/`Extra`
  与内部记录共享底层 map；CLI / HTTP API 改写快照会污染后续读取。改为 `cloneLockInformation`。
- **清理路径按条件删除能力分流**（`sweep.go`）。`CapabilityAtomicDelete` 此前没有任何消费方，
  而对象存储族的 `DeleteWithVersion` 是「读—比对—无条件删除」，读与删之间有人重新持有就会
  把**新记录一起删掉**（TOCTOU 误删活锁）。现在声明了能力的后端物理删除，未声明的降级为
  `UpdateWithVersion` 改写墓碑（`LockCount=0`、版本 +1、`Extra` 打
  `storage-lock-sweep-cleaned` 水位标记），下一轮按标记跳过；`SweepResult` 新增
  `MarkedForCleanup` 与 `Swept` 分开统计，运维能看出当前后端是哪种清理模式。
  降级不改 fencing token 单调性——版本照常递增，记录留成墓碑而不是消失。

### 文档

- `HealthCheckable` 口径校正为实测 25 仓，能力矩阵同步。
- `SupportsAtomicDelete` 补全语义契约与真实消费方，并说明它为何不在 `MustCapabilities` 里。

## v0.4.4
_发布日期：2027-01-01_

- docs: 发布记录补「补发 tag 的公共代理抓取滞后」实证：`v0.4.2`/`v0.4.3` 推送十余分钟后 goproxy.cn 与
  proxy.golang.org 仍 404（`@v/list` 只到 v0.4.1），但 `GOPROXY=direct go list -m -json` 能解析出
  `v0.4.2`/`v0.4.3` 与时间戳 —— tag 有效，别据此判断发布失败。

## v0.4.3
_发布日期：2027-01-01_

- docs: 发布记录改为不随补发 tag 漂移的表述（「最终 tag 以 `git describe --tags --abbrev=0` 为准」），
  并如实记录补发 tag 的 goproxy 冷缓存探测结果（`v0.4.1` 重试后 200、`v0.4.2` 写入时仍 404 但
  `git ls-remote` 确认远端 sha 存在），删掉对不存在的 `v0.4.3` 的提前引用。

## v0.4.2
_发布日期：2027-01-01_

- docs: 发布记录口径改为 89 仓（新增 3 个纯文档补发 tag：go-storage v0.2.2 / go-storage-lock v0.4.1 /
  storage-lock-http-api v0.4.3），使「所有改动仓 tag 覆盖 HEAD」在 `tag..HEAD` 层面成立（102/102 `ahead=0`）。

## v0.4.1
_发布日期：2027-01-01_

- docs: 新增 `docs/ops/2027-01-01-RELEASE_RECORD.md`（第二轮迭代发布记录：86 仓新 tag、L0→L6 分层、16 个后端真实探活、nil 接收者 SIGSEGV 与 ZooKeeper 就绪判据两个真实缺陷修复），`docs/README.md` 补索引。
- docs: `docs/ops/2026-12-30-NEXT_RELEASE_PLAN.md` 中 P1-4（HealthCheckable 零实现）与 P2-3（`/locks*` 零鉴权）标记完成并补落地记录。

## v0.4.0
_发布日期：2027-01-01_

- test: 补齐 `TestFairStorageLock_FIFOOrder`（原先 `t.Skip`）：三个持有者按入队顺序严格交接，断言只依赖获取顺序记录而非 sleep 猜时序；`-count=5` 稳定通过。

- feat: 新增 `scripts/ci-coverage.sh`（仓内自带完整实现，可单独 clone 后运行）：统计生态里 Go 模块仓的 CI 覆盖，输出 `GO_TOTAL/GO_WITH_CI/GO_WITHOUT_CI` 汇总行，无 CI 的 Go 仓存在时退出码 1，可直接作为门禁。
- docs: `docs/ops/2026-12-30-NEXT_RELEASE_PLAN.md` 中 P1-2 标记完成并补落地记录（73 仓 go-version-file、6 核心仓 schedule、新增 `scripts/ci-coverage.sh` 统计 102/102 Go 仓有 CI）。
- docs: `docs/ops/2026-12-30-NEXT_RELEASE_PLAN.md` 中 P1-3 标记完成并补落地记录（92 仓依赖升级、94 仓分层重打 tag、`release-check --checks-only` PASS=306 FAIL=0）。
- ci: workflow 改用 `go-version-file` 读取 go.mod 的 Go 版本，不再写死 1.23/1.25
- ci: workflow 增加每周 `schedule` 触发（周一 03:00 UTC），上游依赖发新版后可自动发现下游退化

## v0.3.9
_发布日期：2026-12-30_

- build: 依赖对齐到 go-storage v0.2.0

## v0.3.8
_发布日期：2026-12-30_

### 文档

- 新增 `docs/ops/2026-12-30-NEXT_RELEASE_PLAN.md`：发布后全生态差距审核与下个版本迭代计划，
  P0×3（测试门禁未覆盖真实后端、coordination 下游视角编译失败、队列 payload 因依赖版本陈旧
  而丢失）、P1×4、P2×6，每条含实测证据（`release-check` 汇总 `PASS=505 FAIL=5`、5 条 FAIL 明细、
  `/tmp/t4/repro` 复现、版本分布统计）、验收标准与预计改动仓；`docs/README.md` 追加索引。
  仅文档，无代码变更。

## v0.3.7
_发布日期：2026-12-30_

### 文档

- `docs/README.md` 索引描述同步：发布决策中的 B1 标注为「已于 2026-12-30 解除」。
  仅文档，无代码变更。

## v0.3.6
_发布日期：2026-12-30_

### 文档

- 发布决策回写实际结果：B1（coordination 未发 tag）已解除，全量 `--build-only`
  连续 3 轮 PASS=408 FAIL=0，全表转 GO 并完成发布；判定时的原始证据保留。
  仅文档，无代码变更。

## v0.3.5
_发布日期：2026-12-30_

### 文档

- 发布记录补充说明：`go-storage-lock` 本轮发了两个 tag——`v0.3.3`（LeaderElection 失主状态、
  哨兵别名、`getLockInformation` 错误映射等代码修复）与 `v0.3.4`（发布记录文档）。
  仅文档，无代码变更。

## v0.3.4
_发布日期：2026-12-30_

### 文档

- 新增 `docs/ops/2026-12-30-RELEASE_RECORD.md`：本轮实际发布的 95 仓新旧版本对照、
  L0→L8 分层执行结果、goproxy.cn 可拉验证、全量 `release-check` 与 `GOWORK=off` 构建结论、
  回滚预案；`docs/README.md` 索引同步。仅文档，无代码变更。


## v0.3.3
_发布日期：2026-12-30_

### 修复

- `LeaderElection` 在确认失主后 `IsLeader()` 仍为 `true`：`Campaign` 之前从未把
  核心锁的 `OnLockLost` 接到选举状态上，`forwardLeaderInfo` 也只在记录上
  `LockCount==0` 时推空值、从不改写本地身份。结果是 leader 的记录被删除或被别的
  进程接管后，`Leader()` 已经返回新 leader 或 `ErrLockNotFound`、`Observe` 也收到
  了通知，旧 leader 的 `if le.IsLeader()` 业务守护却仍在执行，与接管方同时干活。
  现在构造选举时串联 `OnLockLost → markLost`（清 `isLeader` 并只推一次空值，
  幂等、非阻塞），转发路径也按记录归属判定；调用方自己提供的 `OnLockLost` 被保留
  并继续调用。新增 `NewLeaderElectionWithOptions` 以便调整租约时长。
- 错误哨兵 `ErrVersionMiss` / `ErrLockNotFound` / `ErrLockAlreadyExists` 改为
  `go-storage` 同名哨兵的别名（同一错误对象），依赖升级到 `go-storage v0.1.1`。
  `errors.Is` 两边等价，调用方无需改动。
- `getLockInformation`：只有 `errors.Is(err, ErrLockNotFound)` 才映射为"锁不存在"；
  其它 Get 错误原样上抛。此前**任何** Get 错误（包括网络/权限/服务端故障）都会被
  当成"锁不存在"——看到故障就以为锁是空的，会把抢占路径放开；同时故障路径的
  `ActionStorageGetError` 事件也被吞掉。`("", nil)` 作为历史实现兼容仍按不存在处理。

### 新增

- `LatencyHistogram`：固定桶延迟直方图，零外部依赖。默认桶从 1ms 到 10s，
  末桶为 `+Inf`（所有超出最大边界的样本归入其中），支持自定义边界
  （`NewLatencyHistogram`）与 `Snapshot()` 导出。
- `LockMetrics` 新增延迟观测：`LockMetricsSnapshot` 增加
  `AcquireLatency`（从发起到成功拿到锁的耗时）与 `WaitDuration`（每次获取过程中
  `ActionSleep` 累计休眠时长）两个分桶直方图。按事件树的 `RootID` 配对
  Begin/Sleep/Success，失败的获取不产生样本也不会残留待配对状态。
  `NewLockMetricsWithBuckets` 可自定义桶边界；`NewLockMetrics` 行为不变。
- `LockMetricsSnapshot` 现在可以直接映射成 Prometheus histogram：
  `Bounds`/`Counts`/`Sum`/`Count` 与 client_golang 的桶语义一致。


## v0.3.0

### 新增

- `Sweep` / `SweepStale` / `SweepOptions` / `SweepResult`：僵尸锁清理。
  默认 `Sweep` **只删已释放且超过保留期的墓碑**，绝不碰 `LockCount>0` 的记录；
  `SweepStale` 是运维手动动作，额外清理"仍标记持有但租约过期超过窗口"的僵尸。
  删除一律走 `DeleteWithVersion` 条件删除，并发重新持有导致版本变化时计为
  `Failed` 而不报错。时间基准用 `Storage.GetTime`，不用本机时钟。
  支持 `DryRun` 与 `BatchSize` 截断。
- `SweepRunner`：可启停的后台清理器，供 http-api / gRPC / cloud-api 复用同一套
  清理口径（`Start`/`Stop` 幂等，`Sweep`/`SweepStale`/`DryRun` 手动入口）。

## v0.2.0

### 新增

- `StorageLockWithMetadata.AttachMetadata`：给已持有的锁原子地附加/替换 `Extra`，
  不必为了写元数据重新走一遍获取流程（那会推进 fencing 版本、改变 `LockCount`）。
- `NewStorageLockWithMetadataOptions`：用调用方给定的选项构造带元数据的锁。
  此前只有默认选项构造器，导致"申请 10 秒租约、再附加元数据"的调用方会被
  悄悄拉长到默认的 5 分钟租约。

### 修复

- `ErrLockNotBelongYou` 的文案由 `v not belong you` 改为
  `lock does not belong to this owner`——这条错误会直接出现在 CLI 的 JSON 里，
  调用方靠它判断"是不是我的锁"。

## v0.1.0

### 破坏性变更

- `FairLock.Lock / TryLock / UnLock` 增加 `ownerId` 参数。旧实现把
  `fairlock-<lockId>` 当 owner，同一 lockId 上所有客户端共用一个 owner，
  导致两个进程可以同时持锁，且一方 `UnLock` 会连带释放另一方持有的锁。
  现在每次调用由调用方传入自己的身份。
- `NewMultiLock(ownerId string, locks ...*StorageLock)` 增加 `ownerId` 参数。
- `FairStorageLock` 改名为 `LocalOrderedLock`（旧名保留为类型别名）。它只在
  本进程内排队，不提供跨进程公平；需要跨进程顺序时用 `FairLock` 或
  `StorageLockOptions.Fair`。

### 修复

- **`FairLock` 互斥失效（v0.0.6 / v0.0.7 均受影响）**：见上。已补三组回归测试
  （双实例互斥、释放作用域、并发临界区），并验证这些测试对旧实现会失败。
- 公平排队登记增加 `Until` 截止时间，等待者崩溃后来的实例可以清理过期登记，
  不会永久堵住队列。
- 看门狗确认持有权丢失时取消业务 context（`ErrLockLost`），并区分"租约到期"
  与"被他人接管"，不再对正常释放误报丢失。
- 续租间隔与租约过期之间强制保留安全余量，避免抖动导致租约被提前抢占。
- `stopWatchDog` / `signalOwnershipLost` 的互斥死锁（持有 `watchDogMu` 等待退出
  与看门狗等待该锁）。
- `Stop` 无法打断卡在存储 RPC 里的 goroutine 导致的 liveness 泄漏。
- `SetEvent` 替换事件源的数据竞态。

### 新增

- `CapabilityAtomicBatch` / `AtomicBatchStorage`：跨 key 全有全无锁必须由存储
  在同一次线性一致提交里完成。没有该能力的存储会被 `NewMultiLock` 拒绝，
  不再退化成逐把加锁再宣称原子。
- `StorageLockWithMetadata`：string map 扩展字段随锁记录持久化。
- `LockMetrics`：进程内事件计数，可交给 Prometheus / OpenTelemetry 导出。
- 公平队列跨进程生效，不依赖进程内内存队列。

### 依赖

- 升级 `go-storage` 到 v0.1.0（新增 `LockInformation.Extra`、`LockWaiter.Until`、
  `CapabilityAtomicBatch` / `CASOp` / `AtomicBatchStorage`）。

## v0.0.7

- 支持无服务端时钟/无原子删除的存储介质接入。
- 暴露 fencing token；释放后保留墓碑记录，版本继续递增。
- `TryUpgrade` / `Downgrade` 读写锁升降级；写意图阻止写饥饿。
- 修复看门狗雪崩、无效防御、回滚墓碑不一致等理论漏洞。

## v0.0.6

- 订阅通知接通存储原生 Watch，具备跨实例可见性。
- 修复 `UpdateWithVersion` 在记录不存在时误报不可重试错误。
