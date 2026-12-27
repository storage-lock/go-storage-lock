# 分布式锁能力差距清单

> **判定日期：2026-12-28。** 本文回答的是「**还差什么**」，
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
**差距不在「有没有锁」，而在三处：**

1. **多 key 原子锁在生产介质上不可用** —— 53 个具体后端里只有 `go-memory-storage` 声明 `CapabilityAtomicBatch`。
2. **过期判定仍是客户端绝对时间戳** —— etcd 没用 `clientv3.Lease`、Redis 没用 TTL、ZK 没用临时节点，
   `C2`（过期依赖壁钟）依旧成立。
3. **服务层与协调层不对齐** —— HTTP/gRPC/Cloud 只暴露互斥锁，协调原语只在 Go 库与 CLI 里有；
   而 gRPC 仓压根没有传输层，Java/Python 只能拿写锁。

另有一处**实测出来的正确性缺陷**：`LeaderElection.IsLeader()` 在失主后不回退，旧 leader 会继续自称领导。

---

## 一、抽象层（`go-storage`）

| 能力 | 状态 | 证据 |
|------|------|------|
| 10 方法 `Storage` 接口 + 5 个能力位 | 已实现 | `go-storage/storage.go`（`CapabilityCAS:40`、`ReliableTime:51`、`AtomicDelete:61`、`Watch:65`、`AtomicBatch:71`） |
| 跨 key 全有全无接口 `AtomicBatchStorage.CompareAndSwapBatch` | 已实现（接口） | `go-storage/storage.go:221`（`CASOp`，`ExpectedVersion==0` 表示必须不存在）、`:246`（接口） |
| 哨兵错误统一 | 已实现 | `go-storage/errors.go`；`go-storage-lock/errors.go` 用别名指向同一对象 |
| 轮询兜底 Watch | 已实现 | `go-storage/polling_lock_watcher.go`（500ms），50 个后端靠它 |
| `HealthCheckable` 健康探测 | **部分** | 接口已定义并接进 HTTP `/health`，但**没有一个存储实现它**（`health_storage=unsupported`） |
| `CapabilityAtomicDelete` 的消费方 | **未实现** | `go-storage/capability.go:48` `SupportsAtomicDelete` **没有任何调用方**；核心释放一律走墓碑 `UpdateWithVersion`（`go-storage-lock/storage_lock_unlock.go:175`），`DeleteWithVersion` 只在 `Sweep` 里用（`sweep.go:195`）。`go-storage/storage.go:53-55` 的注释「支持时释放走 DeleteWithVersion」与实现不符 |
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
| 多锁全有全无 | **受限** | `multi_lock.go:34` `NewMultiLock` 要求 `AtomicBatchStorage`，否则 `ErrAtomicMultiLockUnsupported`；实际只有 memory 满足 → **P0-3** |
| 清单查询 | **有缺陷** | `lock_query.go:70` `ListHeldLocks` 用 `time.Now()` 判 `LeaseExpireTime`，`CountLocks` 继承 → **P0-5** |
| 选主状态 | **有缺陷** | `leader_election.go:130` `IsLeader()` 只由 `Campaign`/`Resign`/`Close` 改写；失主后不回退（实测见 §七）→ **P0-1** |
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
| `LeaderElector` | 已实现 | `leader.go:35`；`Leadership.Lost()` 由 supervisor `markLost`（`:237`）关闭，与核心 `LeaderElection` 的状态残留问题**不同**（后者才是 P0-1） |
| `Queue` 可见性超时队列 | **有缺陷** | `queue.go:52` `clock: time.Now`；`:41` `nextIndex` 声明后从未使用；`Claim` 按 `Storage.List` 返回顺序取元素（`:86`）——**实测不保证 FIFO**（§七）；payload 取自 Claim 前的 `info.OwnerId` 快照（`:106`）→ **P0-2** |
| `DelayedQueue` | **部分** | `delayed_queue.go:65` `clock: time.Now` 判隐藏期（写入侧已用 `storage.GetTime`，读取侧没有）；隐藏期记录的 `OwnerId` 仍是 `dq-owner:<payload>`，外部 `Lock` 会覆盖 |
| `OnceTask` | 已实现 | `once.go:98` `TryRun` / `Complete` / `Abandon`，`TaskRun.Token` |
| `RateLimiter` | 已实现 | `rate_limiter.go` 主路径用 `storage.GetTime`（`:102/133/157`）；`readState` 在 `since` 为零时**兜底**用 `time.Now()`（`:191`） |
| `AtomicLong` | 已实现 | `atomic_long.go:25`，单记录 CAS 循环 |
| `OrderedCompositeLock` | 已实现 | `composite.go:21`，注释明确「不是跨 key 原子锁」 |
| 倒计时闩 / 栅栏 / 条件变量 | **明确不做** | `README.md:20`：单 owner + 重入计数的记录模型表达不了参与者集合、幂等 countDown、屏障代际、broken 状态 |
| RedLock / quorum | **明确不做** | `README.md:22`、`go-storage-lock/README.md:41` |
| 跨后端语义测试 | **缺口** | 测试脚手架 `coordination_test.go:41` 的 `List` **固定返回空切片**，Queue/DelayedQueue 这类 List 驱动的原语只能靠 `memory_storage` 单独测；`go-storage-lock-test` 里 `grep coordination` 零命中 → **P1-3** |

## 五、服务端与 CLI

| 组件 | 状态 | 证据 |
|------|------|------|
| HTTP API | 已实现 | `admin/service.go:91-96`（`/locks`、`/locks/{id}`、`/locks/{id}/waiters`、`/locks/{id}/events` SSE、`/health`、`/admin/*`）、`sse.go:32`、`serverside.go:34`（`AdminToken` → `Authorization: Bearer`） |
| HTTP API 的租户鉴权范围 | **仅运维端点** | 锁读写接口本身**没有鉴权**，多租户只靠路径前缀拆分（`README` 的 nginx/前缀方案），安全边界落在反代上 |
| Cloud API | 已实现 | `server.go:63-69`（`/api/v1/{tenant,endpoints,locks}`）；HMAC 租户、发现文档、多节点共用存储；TLS（`main.go:37`） |
| gRPC API | **无传输层** | `go.mod` 无 `google.golang.org/grpc`；无 `gen/`；无 `net.Listen`/`grpc.NewServer`；`admin.proto:8-10` 只有 `Admin` 两个 rpc。`LockService` 只是核心逻辑 + `grpcCodeFor` 建议映射 → **P1-4** |
| 服务端暴露的协调能力 | **缺口** | HTTP/Cloud 的 `AcquireRequest` 只有 `Mode/TTL/Wait`（`admin/service.go:130`、`cloud/server.go:296`），**没有 `fair`**；信号量、队列、once、计数器、限流在服务端全都没有（`grep Semaphore\|Queue\|OnceTask\|AtomicLong` 零命中）→ **P1-2** |
| CLI | 已实现 | 16 个 `skills` 子命令（`go run . skills` 实测列出）；`--fair`（`skill_lock.go:21`）；11 个后端（`--storage ""` 实测报出 cloud/firebase/mariadb/memory/mongodb/mysql/postgresql/redis/sql-server/sqlite3/tidb） |
| Agent skills 仓 | 已实现 | `go-storage-lock-skills`：5 个 `SKILL.md` + `smoke-test.sh` |
| Cloud 默认监听 | **P2** | `main.go:33` `--addr` 默认 `:8080`（所有网卡）；文档要求放反代后面，但默认值本身值得收紧 |
| 高可用 | **部分** | Cloud 有多节点共用存储的部署说明（`README` §多节点）；HTTP API 是单进程无状态服务，多实例靠反代 + 共享存储，没有集群成员/故障切换实现 |

## 六、多语言绑定

| 项 | 状态 | 证据 |
|----|------|------|
| Python `LockClient` | **部分** | `lock_client.py:21` `acquire(..., mode="write", ttl="", wait=False)`：有 `mode`/`wait`，**没有 `fair`**；无 `events`/SSE |
| Java `LockClient` | **部分** | `LockClient.java:37` `mode` 硬编码 `"write"`，**不能拿读锁**；无 `wait`/`fair`；`release` 返回 void；无 `events` |
| Java 构建入口 | **缺口** | 无 `pom.xml`、无 `build.gradle`，只有 `src/`；`.class` 未入库，无法在 CI 里编译验证 → **P1-5** |
| 手写 JSON 解析 | 已知限制 | Java 用字符串扫描 `field(json,key)` 取字段，字段名顺序/转义变化会脆断 |

## 七、实测记录（本轮新增）

三个探针都是在 `GOWORK=go.work` 下用真实 `memory_storage` 跑的，跑完即删，仓内无残留：

1. **Queue 不保证 FIFO**（`go-storage-lock-coordination`）
   连续 Push `job-a..job-e` 后依次 Claim，得到
   `claimed order=[job-b job-d job-a job-c job-e]`，期望 `[job-a job-b job-c job-d job-e]`。
   根因：`Claim` 直接遍历 `Storage.List`，顺序由介质决定（memory 是 map 遍历）。
2. **Queue 的 `nextIndex` 是死字段**：`queue.go:41` 声明后全仓无读写。
3. **LeaderElection 失主后 `IsLeader()` 残留**（`go-storage-lock`）
   alice `Campaign` 成功后删除记录 → `Leader()` 返回 `lock not found`，`IsLeader()` 仍 `true`；
   让 bob 接管并等 8s → `Leader()` 返回 `"bob"`，`alice.IsLeader()` 仍 `true`。
   `Observe()` 能收到 `"bob"`（订阅转发正常），但**没有任何代码把 `isLeader` 置回 false**。
   业务侧若用 `if le.IsLeader()` 做守护，会与真正的 leader 同时执行。

## 八、缺口分级与建议动作

### P0 —— 影响核心正确性承诺

| # | 缺口 | 影响 | 建议动作 | 任务 |
|---|------|------|----------|------|
| P0-1 | `LeaderElection.IsLeader()` 失主后不回退 | 双 leader 同时干活 | 接 `OnLockLost` 清状态 + `Observe` 推空值；补跨进程接管回归 | T8 |
| P0-2 | `Queue` 非 FIFO、用本机时钟判可见性、payload 快照竞态 | 任务乱序、多机时钟偏移误判、重投递丢 payload | 入队序号 + `storage.GetTime` + 抢到锁后重读 payload | T2 |
| P0-3 | `AtomicBatch` 只有 memory | `MultiLock` 在生产介质不可用 | etcd 用 `Txn`、Redis 用单 Lua 实现 `CompareAndSwapBatch` | T4 |
| P0-4 | 过期判定仍是客户端绝对时间戳（etcd 无 Lease、Redis 无 TTL、ZK 无临时节点） | 时钟跳变/长暂停下租约边界不可靠；`C2` 仍「部分具备」 | 至少给 etcd/Redis 补服务端租约（Lease/TTL 随记录刷新），或在文档里把这条锁死为已知限制 | 待排期 |
| P0-5 | `ListHeldLocks`/`CountLocks` 用 `time.Now()` | 多机时钟偏移把有效锁报成已过期 | 改走 `storage.GetTime` | T3 |

### P1 —— 一致性与覆盖面

| # | 缺口 | 影响 | 建议动作 | 任务 |
|---|------|------|----------|------|
| P1-1 | `CapabilityAtomicDelete` 无消费方，注释与实现不符 | 清单失真、调用方误以为释放会删记录 | 改注释、或真的在支持时走 `DeleteWithVersion`（会牺牲 fencing 单调性，需权衡） | 文档修正（本轮已在 `CURRENT_CAPABILITIES.md` 标明） |
| P1-2 | 服务端不暴露协调原语与 `fair` | CLI 能做、HTTP/Cloud 客户端做不了，能力割裂 | 在 HTTP/Cloud 增加 `fair` 与 `/semaphore`、`/queue` 端点（复用 coordination） | 待排期 |
| P1-3 | coordination 原语无跨后端语义测试；脚手架 `List` 空切片 | List 驱动的缺陷测不出来 | 修脚手架 + 每个原语至少 memory + 一个持久介质 | T5 |
| P1-4 | gRPC 仓无传输层却像 gRPC 服务 | 用户按 README 生成代码后没有 server 可跑 | 二选一：真实现 grpc-go 传输，或如实降级为「核心逻辑层」 | T6 |
| P1-5 | Java/Python 只有写锁；Java 无构建入口 | 多语言绑定只能用一半能力，无法在 CI 验证 | 补 `mode/wait/fair`、Java 构建文件、明确列出未支持接口 | T7 |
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
| D9 多资源原子锁 | 具备（理论） | **具备但不实用** | 只有 memory 实现 `AtomicBatch` → P0-3 |
| D10 订阅唤醒 + 可观察 | 部分 | **具备** | `lock_wait_notify.go` 等待路径已接 `LockWatchable` |
| C1 RedLock | 明确拒绝 | 明确拒绝 | 模型选择 |
| C2 过期不用客户端壁钟 | 部分 | **部分** | 锁算法不读 `time.Now`，但租约是客户端写的绝对时间戳；etcd/Redis/ZK 的服务端租约能力未接 |

结论：定义性 10 条全部「具备」，其中 **D9 是纸面具备（仅 memory 可用）**，**C2 仍是部分具备**。
按「只要有一条部分具备就不算到上限」的规则，**整体仍未到业界上限**，差距集中在本文 P0 五条。

---

## 十、维护约定

- 修完一条 P0/P1 就把本表对应行改成「已实现」并写 commit / 代码位置。
- 数字（53 后端 / 49 可建锁 / 12 AtomicDelete / 1 AtomicBatch / 52 Watch / 26 locks）与
  `CURRENT_CAPABILITIES.md` 必须一致，改动后重跑 `scripts/verify_capabilities.py`。
- 探针不许留在仓里：复现脚本跑完即删，只把结论和命令写进本文。
