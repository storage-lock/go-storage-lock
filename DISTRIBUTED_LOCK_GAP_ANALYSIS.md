# 分布式锁能力差距清单

> **判定日期：2026-12-29（T2~T8 修复轮 + P0-4 记录级租约 + P1-2 协调端点的复核；P0-1/P0-2/P0-3/P0-4/P0-5、P1-2/P1-3/P1-4/P1-5 已修复，状态列同步更新于 §八）。**
> 本文回答的是「**还差什么**」，
> [`CURRENT_CAPABILITIES.md`](CURRENT_CAPABILITIES.md) 回答的是「**现在有什么**」。
> 两份文件同口径：数字都来自源码与 `scripts/verify_capabilities.py`，
> 结论都标注了代码位置。历史报告（`COVERAGE_*REPORT.md`、`DISTRIBUTED_COORDINATION_IMPLEMENTATION_REPORT.md`、
> 根目录的 `分布式锁能力与业界上限对照.md`）**不是当前能力清单**，只作溯源。
>
> 对照口径：Kleppmann fencing token、ZooKeeper 顺序临时节点 + watch 前一个、etcd Lease/Txn/revision、
> Redisson watchdog / Fair Lock / RFencedLock、Redis 单实例 `SET NX PX` + Lua 校验。
> RedLock 仍是明确拒绝项（理由见 `README.md` 能力边界）。

---

## 一句话结论

**锁原语的十条定义性能力全部具备**（历史上判为「部分具备」的 D3/D7/D10 已在本轮之前的实现里补齐）；
本轮（T2~T8）修掉了四处 P0 缺陷与五处 P1 缺口，**剩余差距只剩三处：**

1. **过期判定仍是客户端绝对时间戳** —— etcd 没用 `clientv3.Lease`、Redis 没用 TTL、ZK 没用临时节点，
   `C2`（过期依赖壁钟）在 etcd/Redis 上已被记录级服务端租约覆盖，其余后端依旧成立。
2. **服务层与协调层仍不对齐** —— HTTP/Cloud 只暴露互斥锁（本轮已加上 `fair`），信号量/队列/once/计数器/限流
   在 HTTP/Cloud 上仍然没有端点；协调原语目前只在 Go 库与 CLI 里有。
3. **其余可观测/运维项**：HTTP 锁端点无鉴权、35 个后端无同名 locks 封装。
   （`HealthCheckable` 已有 12 个实现、`CapabilityAtomicDelete` 已有真实消费方、
   Cloud 默认监听已收紧为回环，三项均于 2027-01-02 关闭，详见下表。）

已修复（本轮）：多 key 原子锁已在 etcd/Redis 生产介质可用（`CapabilityAtomicBatch` 从 1 个增到 3 个）；
`Queue` 的 FIFO/时间源/payload 竞态；`ListHeldLocks` 的本机时钟；`LeaderElection` 失主不回退；
gRPC 仓真实传输层；Java/Python 客户端的读锁与 `wait`/`fair`。

---

## 一、抽象层（`go-storage`）

| 能力 | 状态 | 证据 |
|------|------|------|
| 10 方法 `Storage` 接口 + 5 个能力位 | 已实现 | `go-storage/storage.go`（`CapabilityCAS:40`、`ReliableTime:51`、`AtomicDelete:61`、`Watch:65`、`AtomicBatch:71`） |
| 跨 key 全有全无接口 `AtomicBatchStorage.CompareAndSwapBatch` | 已实现（接口） | `go-storage/storage.go:221`（`CASOp`，`ExpectedVersion==0` 表示必须不存在）、`:246`（接口） |
| 哨兵错误统一 | 已实现 | `go-storage/errors.go`；`go-storage-lock/errors.go` 用别名指向同一对象 |
| 轮询兜底 Watch | 已实现 | `go-storage/polling_lock_watcher.go`（500ms），50 个后端靠它 |
| `HealthCheckable` 健康探测 | **已实现** | 接口 `go-storage/health_checkable.go:9`。**11 个仓直接定义 `Health(ctx) error`**（cassandra/etcd/filesystem/leveldb/mariadb/memory/mongodb/redis/sqlite3/tidb/zookeeper），另由 SQL 基类 `go-sql-based-storage` 提供、被 13 个嵌入它的仓继承（access/dameng/db2/firebird/mysql/oceanbase/oracle/percona/postgresql/snowflake/sqlserver/sybase/teradata），**合计 25 个仓可通过 `/health` 的 HealthCheckable 断言**。契约测试 `go-storage-lock-test/backends/health_contract_test.go`（`TestDirectImplementations` + `TestSQLBaseClassContract`）锁住这份名单，任一仓丢掉 Health 方法集立刻红 |
| `CapabilityAtomicDelete` 的消费方 | **已实现** | 消费方是墓碑清理：`go-storage-lock/sweep.go:235` 按 `HasCapability(s, CapabilityAtomicDelete)` 分流，`sweepDelete`（`:234`）对声明该能力的后端走 `DeleteWithVersion`，未声明的（S3/OSS/BOS 等「读-比对-无条件删除」）降级为 `UpdateWithVersion` 改写带 `storage-lock-sweep-cleaned` 标记的墓碑，消除 TOCTOU 误删。核心**释放**路径仍一律写墓碑（`storage_lock_unlock.go`），此位只影响清理能否物理删除；`go-storage/capability.go:46` 的契约注释与 `storage.go` 释放注释已于 2027-01-02 对齐 |
| 迭代器单条坏记录的错误传递 | **未实现** | `List` 迭代器没有错误通道；`sweep` 等四个调用方也不检查（`REVIEW_BACKENDS.md` §7 已记录） |

## 二、核心锁（`go-storage-lock`）

| 能力 | 状态 | 证据 |
|------|------|------|
| 独占锁 + 仅持有者释放 | 已实现 | `storage_lock_lock.go:24`（`Lock`）、`:107`（`TryLock`）、`storage_lock_unlock.go:15`（`UnLock`） |
| 租约到期可接管 | 已实现 | `lockExists:157` / `lockExpired:189`，时间来自 `GetTime` |
| 自动续租（看门狗） | 已实现 | `watch_dog_commons_impl.go:162`；`DisableWatchDog` 可关 |
| 失锁通知（可取消业务 ctx） | 已实现 | `watchdog_lost.go:26` `classifyWatchdogRefresh` 三态、`:96` `loseHold`；`OnLockLost`（`storage_lock_options.go:145`）、`OwnedContext` / `ErrLockLost` |
| 单调 fencing token，墓碑不回退 | 已实现 | `storage_lock_fencing.go:18`；`ErrVersionExhausted`（`errors.go:18`）；释放写 `LockCount=0` 墓碑（`storage_lock_unlock.go:182`） |
| 可重入 + 深度上限 | 已实现 | `lockReentry:247`、`MaxReentrantDepth` |
| 可取消阻塞 / 非阻塞尝试 | 已实现 | `Lock` 的等待循环（`storage_lock_lock.go:64-99`），`TryLock` 只试一次 |
| 跨进程公平队列 + 崩溃等待者剔除 | 已实现 | `Fair`（`fair_lock.go:26`）、`fair_waiter_lifetime.go`（`Until` 截止 `lock_information.go:63`、`pruneExpiredWaiters:30`、`dropExpiredWaiters:107`，调用点 `storage_lock_lock.go:190`、`storage_lock_rw.go:57`） |
| 读写锁 / 升级 / 降级 / 写意图 | 已实现 | `storage_lock_rw.go:15/47/338/360/423/493`，`ReadOwners`（`lock_information.go:37`） |
| 等待靠订阅而非盲自旋 | 已实现 | `lock_wait_notify.go:21` `waitForLockChange` 用 `LockWatchable.Watch`，失败才退回定时等待 |
| 多锁全有全无 | 已实现（memory / etcd / redis） | `multi_lock.go:34` `NewMultiLock` 要求 `AtomicBatchStorage`，否则 `ErrAtomicMultiLockUnsupported`；`go-etcd-storage` 用单个 `Txn`、`go-redis-storage` 用单个 Lua 脚本实现 `CompareAndSwapBatch`，生产介质可用（P0-3 已修） |
| 清单查询 | 已实现 | `lock_query.go:70` `ListHeldLocks` 已改用 `storage.GetTime` 判 `LeaseExpireTime`，`CountLocks` 继承（P0-5 已修，commit 7d1547e） |
| 选主状态 | 已实现 | `leader_election.go:46` `NewLeaderElectionWithOptions` 串联 `OnLockLost → markLost`（`:246` 清 `isLeader` 并只推一次空值），`forwardLeaderInfo:207` 按记录归属判定；回归 `leader_election_ownership_test.go`（P0-1 已修，commit f1a10a5） |
| 批量 / 半异步 API | **未实现** | 全仓 `grep Bulk\|SemiAsync\|Async` 零命中（不是缺陷，只是没有面向高吞吐的批量接口；需要靠 `MultiLock` 的批次或应用侧并发） |

## 三、Locks 便利封装（`go-*-locks`，26 个）

| 项 | 状态 | 证据 |
|----|------|------|
| 26 个薄封装，时间源可注入 | 已实现 | 逐个仓均有 `*_test.go`；`SetDefaultTimeProvider` + `*WithStorageOptions` 入口 |
| 35 个具体后端没有同名封装 | **缺口** | 16 个 S3 系复用 `go-s3-locks`（`NewS3LockByClient/Endpoint`）、SQL 系复用各自绑定；但 `oracle`/`db2`/`sybase`/`teradata`/`dameng`/`snowflake` 等**只能自己拼 `sql_based_storage`**，没有通用 `go-sql-based-locks` |
| `go-sqldb-locks` 只识别 4 种驱动 | 已知限制 | mysql/postgres/sqlite3/mssql；其它 SQL 后端塞给它会被拒（`REVIEW_FACTORY_AND_LOCKS.md` §2） |

## 四、协调原语（`go-storage-lock-coordination`）

| 原语 | 状态 | 证据、限制 |
|------|------|-----------|
| `Semaphore` 固定 slot | 已实现 | `semaphore.go:45`；`PermitTTL>0` 可过期。**剩余时间用本机时钟**：`acquiredAt=time.Now()`（`:134`）、`ExpiresIn` 用 `time.Since`（`:248`） |
| `LeaderElector` | 已实现 | `leader.go:35`；`Leadership.Lost()` 由 supervisor `markLost`（`:237`）关闭；核心 `LeaderElection` 的状态残留（P0-1）本轮已修（f1a10a5），两条路径现在都只在确认失主时清状态 |
| `Queue` 可见性超时队列 | 已实现 | 入队序号决定交付顺序（`List` 顺序不再影响 FIFO），可见性/重投递用 `storage.GetTime`，payload 随记录存活而非快照（P0-2 已修，commit 585006c） |
| `DelayedQueue` | 已实现 | 隐藏期判定改走存储时间；就绪 payload 与就绪时刻一起随记录存活，不再寄存在 `OwnerId` 里（P0-2 同批修复） |
| `OnceTask` | 已实现 | `once.go:98` `TryRun` / `Complete` / `Abandon`，`TaskRun.Token` |
| `RateLimiter` | 已实现 | `rate_limiter.go` 主路径用 `storage.GetTime`（`:102/133/157`）；`readState` 在 `since` 为零时**兜底**用 `time.Now()`（`:191`） |
| `AtomicLong` | 已实现 | `atomic_long.go:25`，单记录 CAS 循环 |
| `OrderedCompositeLock` | 已实现 | `composite.go:21`，注释明确「不是跨 key 原子锁」 |
| 倒计时闩 / 栅栏 / 条件变量 | **明确不做** | `README.md:20`：单 owner + 重入计数的记录模型表达不了参与者集合、幂等 countDown、屏障代际、broken 状态 |
| RedLock / quorum | **明确不做** | `README.md:22`、`go-storage-lock/README.md:41` |
| 跨后端语义测试 | 已补齐 | 脚手架 `testMemoryStorage.List` 改为返回真实记录（`coordination_test.go`）；`t5_semantics_shared_test.go` 七原语 × memory/leveldb/redis 语义套件（`t5_backends_test.go`），commit c203f48（P1-3 已修） |

## 五、服务端与 CLI

| 组件 | 状态 | 证据 |
|------|------|------|
| HTTP API | 已实现 | `admin/service.go:91-96`（`/locks`、`/locks/{id}`、`/locks/{id}/waiters`、`/locks/{id}/events` SSE、`/health`、`/admin/*`）、`sse.go:32`、`serverside.go:34`（`AdminToken` → `Authorization: Bearer`） |
| HTTP API 的租户鉴权范围 | **仅运维端点** | 锁读写接口本身**没有鉴权**，多租户只靠路径前缀拆分（`README` 的 nginx/前缀方案），安全边界落在反代上 |
| Cloud API | 已实现 | `server.go:63-69`（`/api/v1/{tenant,endpoints,locks}`）；HMAC 租户、发现文档、多节点共用存储；TLS（`main.go:37`） |
| gRPC API | 已实现 | `storage-lock-grpc-api`：`lock_service.proto` + `gen/locksvc` 入库、`NewGRPCServer`（`Acquire/Renew/Release/ListLocks/GetLock`）、`status.Error` 按 `grpcCodeFor` 映射、bufconn 端到端测试（commit 9ae672e，P1-4 已修） |
| 服务端暴露的协调能力 | 已实现 | `fair`（commit 3019009）+ 2026-12-29 的协调端点：HTTP `/coordination/{semaphore,queue,once,counter,ratelimit}/{name}/{action}`（`storage-lock-http-api/admin/coordination.go`）、Cloud `/api/v1/{同名单数}/...`（`storage-lock-cloud-api/coordination.go`），两套共用同一错误映射；14 条 HTTP 端到端测试 |
| CLI | 已实现 | 16 个 `skills` 子命令（`go run . skills` 实测列出）；`--fair`（`skill_lock.go:21`）；11 个后端（`--storage ""` 实测报出 cloud/firebase/mariadb/memory/mongodb/mysql/postgresql/redis/sql-server/sqlite3/tidb） |
| Agent skills 仓 | 已实现 | `go-storage-lock-skills`：5 个 `SKILL.md` + `smoke-test.sh` |
| Cloud 默认监听 | **已关闭** | `storage-lock-cloud-api/main.go:37` `const defaultListenAddr = "127.0.0.1:8080"`，显式 `--addr`/`STORAGE_LOCK_ADDR` 仍可覆盖；`deploy/Dockerfile` ENV 同步，启动日志打印 `loopback_only`，非回环且无 TLS 时 warn |
| 高可用 | **部分** | Cloud 有多节点共用存储的部署说明（`README` §多节点）；HTTP API 是单进程无状态服务，多实例靠反代 + 共享存储，没有集群成员/故障切换实现 |

## 六、多语言绑定

| 项 | 状态 | 证据 |
|----|------|------|
| Python `LockClient` | 已实现（除事件流） | `lock_client.py` `acquire(..., mode="write", ttl="", wait=False, fair=False)`，`lock_client_test.py` 桩测试（commit 99f007b）；无 `events`/SSE |
| Java `LockClient` | 已实现（除事件流） | `LockClient.AcquireOptions{mode,ttl,wait,fair}` 与 `acquire(lockId,ownerId,options)`，读锁可用，`LockClientSmokeTest` 三条用例（commit e1e6037）；无 `events` |
| Java 构建入口 | 已补齐 | `pom.xml`（release 17、JUnit 5、surefire），`mvn test` → `Tests run: 3, Failures: 0`（P1-5 已修） |
| 手写 JSON 解析 | 已知限制 | Java 仍用字符串扫描取字段，字段名顺序/转义变化会脆断 |

## 七、实测记录（2026-12-28 首轮发现 → 本轮已修并回归）

三个探针都是在 `GOWORK=go.work` 下用真实 `memory_storage` 跑的，跑完即删，仓内无残留：

1. **Queue 不保证 FIFO**（`go-storage-lock-coordination`）—— **已修复**
   首轮：连续 Push `job-a..job-e` 后依次 Claim，得到 `[job-b job-d job-a job-c job-e]`。
   根因：`Claim` 直接遍历 `Storage.List`，顺序由介质决定。
   修复：按入队序号交付（commit 585006c）。回归：`t5_semantics_shared_test.go` 的
   `TestT5QueueSemanticsAcrossBackends` 在 memory/leveldb/redis 三种介质上 PASS。
2. **Queue 的 `nextIndex` 是死字段** —— **已修复**（随 585006c 一并清掉）。
3. **LeaderElection 失主后 `IsLeader()` 残留**（`go-storage-lock`）—— **已修复**
   首轮：alice 删除记录后 `Leader()` 返回 `lock not found`、`IsLeader()` 仍 `true`；
   bob 接管 8s 后 `Leader()` 返回 `"bob"`、`IsLeader()` 仍 `true`。
   修复：`OnLockLost → markLost` 串联（commit f1a10a5）。回归：
   `leader_election_ownership_test.go` 两条路径修复前 8.20s FAIL、修复后 0.72s PASS。

## 八、缺口分级与建议动作

### P0 —— 影响核心正确性承诺

| # | 缺口 | 影响 | 建议动作 | 任务 |
|---|------|------|----------|------|
| P0-1 | `LeaderElection.IsLeader()` 失主后不回退 | 双 leader 同时干活 | **已修（T8 / f1a10a5）** | T8 ✓ |
| P0-2 | `Queue` 非 FIFO、用本机时钟判可见性、payload 快照竞态 | 任务乱序、多机时钟偏移误判、重投递丢 payload | **已修（T2 / 585006c）** | T2 ✓ |
| P0-3 | `AtomicBatch` 只有 memory | `MultiLock` 在生产介质不可用 | **已修（T4 / etcd 6c58365、redis 6b08e8e）** | T4 ✓ |
| P0-4 | 过期判定仍是客户端绝对时间戳（etcd 无 Lease、Redis 无 TTL、ZK 无临时节点） | 时钟跳变/长暂停下租约边界不可靠；`C2` 仍「部分具备」 | **etcd/Redis 已实现（T1，2026-12-29）**：记录级 `clientv3.Lease` / Redis key TTL，TTL 由记录 `LeaseExpireTime` 派生、只缩短不延长、默认只挂 `LockCount>0` 的记录（墓碑必须活过租约点以保 `D4`）；ZK 临时节点与其余 47 个后端仍是客户端时间戳，见 `CURRENT_CAPABILITIES.md`「服务端租约」 | T1 ✓（残余：其余介质） |
| P0-5 | `ListHeldLocks`/`CountLocks` 用 `time.Now()` | 多机时钟偏移把有效锁报成已过期 | **已修（T3 / 7d1547e）** | T3 ✓ |

### P1 —— 一致性与覆盖面

| # | 缺口 | 影响 | 建议动作 | 任务 |
|---|------|------|----------|------|
| P1-1 | `CapabilityAtomicDelete` 无消费方，注释与实现不符 | 清单失真、调用方误以为释放会删记录 | 清理路径按能力分流（释放仍写墓碑，fencing 单调性不受影响） | **已完成 2027-01-02**：`go-storage-lock/sweep.go:234` `sweepDelete` + `go-storage/capability.go:46` 契约注释；回归用例 `sweep_degrade_test.go` |
| P1-2 | 服务端不暴露协调原语与 `fair` | CLI 能做、HTTP/Cloud 客户端做不了，能力割裂 | **已修**：`fair`（T7 / 3019009）+ 2026-12-29 协调端点（HTTP `admin/coordination.go`、Cloud `coordination.go`，`AdoptPermit`/`AdoptRun` 支撑无状态凭证） | ✓ |
| P1-3 | coordination 原语无跨后端语义测试；脚手架 `List` 空切片 | List 驱动的缺陷测不出来 | **已修（T5 / c203f48）**：七原语 × memory/leveldb/redis | T5 ✓ |
| P1-4 | gRPC 仓无传输层却像 gRPC 服务 | 用户按 README 生成代码后没有 server 可跑 | **已修（T6 / 9ae672e）**：proto 入库 + `NewGRPCServer` + bufconn 端到端测试 | T6 ✓ |
| P1-5 | Java/Python 只有写锁；Java 无构建入口 | 多语言绑定只能用一半能力，无法在 CI 验证 | **已修（T7 / e1e6037、99f007b）**：`mode/wait/fair` + `pom.xml` + `mvn test` 3 条用例 | T7 ✓ |
| P1-6 | `Semaphore.ExpiresIn` 用 `time.Since`（本机时钟） | 多机时钟偏移下剩余时间不准；许可本身仍由 `PermitTTL` watcher 释放 | 用 `storage.GetTime` 计剩余 | 待排期 |
| P1-7 | HTTP 锁读写端点无鉴权 | 能连到端口就能抢别人的锁 | 文档强调「必须放反代且设 `AdminToken`/mTLS」，或加可选的简单 token 校验 | 待排期 |

### P2 —— 文档、运维、低风险

| # | 缺口 | 影响 | 建议动作 |
|---|------|------|----------|
| P2-1 | `storage-lock-ui` 用模板字符串拼 HTML 未转义（`index.html:26-31`） | lock_id/owner_id 来自存储，可注入脚本 | 加 `escapeHTML` |
| P2-2 | Cloud `--addr` 默认 `:8080`（`main.go:33`） | 默认全接口监听 | 默认改 `127.0.0.1:8080`，对外靠显式参数或反代 |
| P2-3 | `go-storage-lock-factory.FairLock` 用进程内 `sync.Map` 排队，README 未声明 | 与核心跨进程 `Fair:true` 语义重复，容易被误当分布式 | README 明确「进程内排队，跨进程请用核心 `Fair`」 |
| P2-4 | 历史报告不在任何 git 仓，`CURRENT_CAPABILITIES.md` 引用它们时远端 404 | 追溯链断了 | 把三份报告收进 `go-storage-lock/` 或注明「仅本地」 |
| P2-5 | 35 个具体后端无同名 locks 封装（SQL 系无通用封装） | 用 oracle/db2/sybase 的人要自己拼 | 增加 `go-sql-based-locks` 通用构造 |
| P2-6 | 无批量/半异步 API | 高吞吐场景要自己并发 | 非缺陷；如需要，按 `AtomicBatch` 已有的批次语义扩展到 lock/renew 批处理 |

---

## 九、D1–D10 复核（相对 2026-10-28 的历史判定）

| 编号 | 历史 | 现在 | 变化依据 |
|------|------|------|----------|
| D1 互斥 + 仅持有者释放 | 具备 | 具备 | 无变化 |
| D2 到期可接管 | 具备 | 具备 | 无变化（`lockExpired`） |
| D3 自动续租 + 失锁通知 | 部分 | **具备** | `OnLockLost` + `classifyWatchdogRefresh` 三态 + `loseHold`（`watchdog_lost.go`） |
| D4 单调 fencing | 具备 | 具备 | 无变化 |
| D5 可重入 | 具备 | 具备 | 无变化 |
| D6 可取消阻塞 | 具备 | 具备 | 无变化 |
| D7 公平队列 + 崩溃等待者剔除 | 部分 | **具备** | `LockWaiter.Until` + `pruneExpiredWaiters` + `dropExpiredWaiters` |
| D8 读写 / 升级 / 降级 / 写意图 | 具备 | 具备 | 无变化 |
| D9 多资源原子锁 | 具备（理论） | **具备** | etcd（单 `Txn`）、redis（单 Lua）也实现了 `AtomicBatch`，`MultiLock` 在生产介质可用（T4） |
| D10 订阅唤醒 + 可观察 | 部分 | **具备** | `lock_wait_notify.go` 等待路径已接 `LockWatchable` |
| C1 RedLock | 明确拒绝 | 明确拒绝 | 模型选择 |
| C2 过期不用客户端壁钟 | 部分 | **etcd/Redis 具备，其余部分** | 锁算法不读 `time.Now`；etcd 记录级 `Lease`、Redis `PEXPIRE` 让介质自己在到期点后清理记录（TTL 由 `LeaseExpireTime` 派生、宁晚勿早）。残余：其余 47 个后端的租约仍是客户端写的绝对时间戳，ZK 未用临时节点；etcd 无服务端时间 API，`GetTime` 仍是本机时钟 + 误差≈1s 的 TTL 反推不采用 |

结论：定义性 10 条全部「具备」且 D9 已脱离纸面（memory/etcd/redis 三种介质可原子批次），
**C2 在 etcd/Redis 上已具备**（记录级服务端租约，2026-12-29 T1），其余后端仍为部分。
按「只要有一条部分具备就不算到上限」的规则，**整体仍未到业界上限**：剩余硬差距是
其余 47 个后端的记录级租约（对象存储/SQL 没有原生租约，只能靠部署层时钟纪律）、
ZK 临时节点（P1-2 的 HTTP/Cloud 协调端点已补齐）。
P0-4 的「记录随 TTL 到期由服务端失效」**不能做成权威语义**：墓碑要保留以保 fencing
版本严格递增，等待队列/计数器/限流把状态编码在 `LockCount`/`Extra`，必须活过租约点，
所以 TTL 只能是兜底（`CURRENT_CAPABILITIES.md`「服务端租约」一节写明了这条边界）。

---

## 十、维护约定

- 修完一条 P0/P1 就把本表对应行改成「已实现」并写 commit / 代码位置。
- 数字（53 后端 / 49 可建锁 / 12 AtomicDelete / 1 AtomicBatch / 52 Watch / 26 locks）与
  `CURRENT_CAPABILITIES.md` 必须一致，改动后重跑 `scripts/verify_capabilities.py`。
- 探针不许留在仓里：复现脚本跑完即删，只把结论和命令写进本文。
