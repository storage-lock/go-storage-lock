# 当前能力清单

> **本文件是"现在有什么"的唯一入口。** 判定日期 2026-12-29（T2~T8 修复轮 + P0-4 记录级租约之后复核；
> 能力口径的最近一次大改见 `go-storage/REVIEW_BACKENDS.md`）。
> 所有数字都由 `scripts/verify_capabilities.py` 从源码核对生成，不引用旧报告：
>
> ```bash
> python3 scripts/verify_capabilities.py --workspace /path/to/storage-lock
> ```
>
> 仓库里的 `COVERAGE_*REPORT.md`、`分布式锁能力与业界上限对照.md`、
> `DISTRIBUTED_COORDINATION_IMPLEMENTATION_REPORT.md` 都是**历史审计记录**，
> 只作溯源参考，结论以本文件与源码为准。
>
> 「现在有什么」看本文；「还差什么」看 [`DISTRIBUTED_LOCK_GAP_ANALYSIS.md`](DISTRIBUTED_LOCK_GAP_ANALYSIS.md)
> （2026-12-28 复核，含 P0/P1/P2 缺口分级与实测缺陷）。两份文件数字必须同步。

## 一句话结论

核心锁原语完备（独占/读写/公平队列/看门狗/fencing/墓碑/清理/指标）；
协调原语（信号量、选主、限流、队列、once、计数器、原子长整型）在
`go-storage-lock-coordination`；服务端（HTTP/Cloud）、CLI 与 Agent skills 已对齐
多租户、限流、指标与清理（gRPC 仓只到核心逻辑层，见下）。**不实现 RedLock**（理由见 `go-storage-lock/README.md` 能力边界）。

已知未补齐的问题（详见 [`DISTRIBUTED_LOCK_GAP_ANALYSIS.md`](DISTRIBUTED_LOCK_GAP_ANALYSIS.md)）：

1. ~~HTTP/Cloud 服务端只暴露互斥锁~~ **P1-2 已于 2026-12-29 补齐**：HTTP API `/coordination/{semaphore,queue,once,counter,ratelimit}/...`、
   Cloud API `/api/v1/{同名单数}/...`，契约见两仓 README，端到端测试 14 条。
2. P0-4 已在 **etcd / Redis** 两种介质上落地记录级服务端租约（见下文「服务端租约」），
   但**其余 47 个可建锁后端仍只有客户端写进记录的绝对时间戳**；ZooKeeper 未接临时节点。
   所以 `C2`（过期不用客户端壁钟）的状态是**「etcd/Redis 具备，其余部分」**，不是全线具备。
   etcd 无服务端时间 API（`LeaseTimeToLive` 响应里没有 `Now` 字段，只能由 GrantedTTL 与剩余 TTL
   反推，实测误差≈1s），因此本仓**不宣称** `GetTime` 取集群时间——租约边界仍由 `GetTime` 决定。

2026-12-28 修复轮（T2~T8）+ 2026-12-29 的 P0-4/P1-2 已补齐的旧缺口：`MultiLock` 的 `AtomicBatch` 从只有 memory 扩到
memory/etcd/redis 三种介质；`Queue`/`DelayedQueue` 的 FIFO、时间源与 payload 竞态；`ListHeldLocks` 的本机时钟；
`LeaderElection.IsLeader()` 失主后回退；`storage-lock-grpc-api` 真实 gRPC 传输层；Java/Python 客户端的读锁与 `wait`/`fair`。

---

## 一、存储后端矩阵

源码扫描结果（`go-*-storage` 仓，共 **57** 个）：

| 分类 | 数量 | 说明 |
|------|-----:|------|
| 抽象基类 | 2 | `go-storage`（接口与能力定义）、`go-sql-based-storage`（SQL 公共实现，子类继承） |
| 工厂 | 1 | `go-sqldb-storage`（按 `*sql.DB` 驱动名返回具体实现，自身不实现 Storage） |
| 远程代理 | 1 | `go-remote-storage`（能力原样转发服务端声明，客户端不补全） |
| 具体后端 | **53** | 下表全部 |

具体后端中：

| 维度 | 数量 |
|------|-----:|
| 直接实现（自述能力） | 34 |
| 条件能力（能力随注入的 `TimeProvider` 增减） | 2（`go-berkeleydb-storage`、`go-hbase-storage`） |
| S3 兼容包装（内嵌 `go-s3-storage`） | 16 |
| 无法自述也无委托（`Capabilities()` 返回空） | 1（`go-firebase-storage`） |
| **声明 `CAS` + `ReliableTime`，核心库允许建锁** | **49** |
| 声明 `AtomicDelete` | 12 |
| 声明 `AtomicBatch`（支持 `MultiLock` 全有全无） | 3（`go-memory-storage`、`go-etcd-storage`、`go-redis-storage`） |
| 声明 `Watch` | 52 |

### 允许建锁的 49 个后端

`access` `cassandra` `ceph` `dameng` `db2` `dynamodb` `etcd` `fastdfs`
`filesystem` `firebird` `glusterfs` `hdfs` `http` `juicefs` `kodo` `ks3` `kv`
`ledisdb` `leofs` `leveldb` `mariadb` `memcache` `memory` `minio` `mongodb`
`moosefs` `mysql` `object-based` `obs` `oceanbase` `oracle` `oss` `percona`
`postgresql` `qingcloud-object` `redis` `riak-s2` `rocksdb` `s3` `snowflake` `sqlite3`
`sqlserver` `sybase` `teradata` `tidb` `us3` `uss` `zenko` `zookeeper`
（前缀统一 `go-`，后缀统一 `-storage`）

比上一版少了 `bos`：BOS 的对象更新**没有 `If-Match` 条件头**，`UpdateWithVersion`
是"读版本 → 无条件覆盖写"，不是一次线性一致提交，因此本仓不声明 `CAS`
（创建侧的 `x-bce-forbid-overwrite` 是真原子的，但半套 CAS 不能当 CAS 用）。

### 不能直接建锁的 4 个后端

| 后端 | 缺什么 | 什么时候能用 |
|------|--------|--------------|
| `go-berkeleydb-storage` | 默认没有 `ReliableTime`：没有服务端时钟 | 注入经过验证的 `TimeProvider` 后可用 |
| `go-hbase-storage` | 同上 | 同上 |
| `go-bos-storage` | 无 `CAS`：更新没有 `If-Match` 条件头，读版本与覆盖写之间有竞态窗口 | **不可用作锁后端**（换介质，或等 SDK 暴露条件更新） |
| `go-firebase-storage` | 声明为空：无 `CAS`（`UpdateWithVersion` 是 GET 再 PUT）、无 `ReliableTime`、无 `Watch`、无 `AtomicDelete`（原来那项是虚标，已摘） | **不可用作锁后端**，`NewStorageLock` 会直接拒绝；CLI 里仍可选，用于观察/清理历史记录 |

> 能力是接口自述，不是证明。跨主机使用前必须按 `go-storage-lock/README.md`
> 的部署约束逐实现、逐拓扑验证（复制、故障切换、时钟）。
> 逐后端的实测结论（含每个后端的 `Capabilities()` 行号、CAS/Watch 的真实实现方式）
> 见 `go-storage/REVIEW_BACKENDS.md`。

### `Watch` 的真实含义：只有 2 个是原生推送

52 个后端声明 `CapabilityWatch`，但**实测只有 `go-etcd-storage`（`clientv3.Watch`）与
`go-redis-storage`（Pub/Sub，失败退 keyevent）是服务端原生通知**；其余 50 个（含全部 SQL、
全部对象存储、全部 S3 包装、`zookeeper`/`mongodb`/`postgresql`/`memcache` 等）都是
`NewPollingLockWatcher(500ms)` 轮询。两者对上层等价（都能在变更后 ~500ms 内唤醒等待者），
但**任何文档说"原生变更通知"都是错的**。`Capabilities()` 里 `Watch` 的语义是
"具备变更检测并唤醒等待者的能力"，不承诺推送方式。

### AtomicDelete：12 个（原 14 个里有 2 个是虚标）

`cassandra` `dynamodb` `etcd` `filesystem` `http` `kv` `ledisdb` `leveldb`
`memory` `redis` `rocksdb` `zookeeper` —— 都是"检查版本与删除在同一次存储访问内完成"。

摘掉的两项：`go-firebase-storage`（GET → 无条件 DELETE 两步）、
`go-memcache-storage`（"CAS 写删除标记 + 另一次 DEL"两步，失败会留幽灵记录，源码注释已写明）。
Object 类（`s3`/`oss`/`obs`/`bos`）从来不声明。

> 消费方（2027-01-02 起）：墓碑清理路径 `go-storage-lock/sweep.go:235` 按
> `HasCapability(s, CapabilityAtomicDelete)` 分流——声明的后端走 `DeleteWithVersion`
> 物理删除；未声明的（对象存储族等"读-比对-无条件删除"实现）降级为
> `UpdateWithVersion` 改写带 `storage-lock-sweep-cleaned` 标记的墓碑，避免清理期间
> 有人重新持锁时被误删。核心**释放**路径仍一律写墓碑（`UnLock` → `UpdateWithVersion`
> 把 `LockCount` 置 0），fencing token 单调性不依赖此位，所以它不在 `MustCapabilities` 里。
> 契约与注释已在 `go-storage/capability.go:46` 对齐，回归用例 `sweep_degrade_test.go`。

### 服务端租约：记录级 TTL 只做兜底（2026-12-29，P0-4）

`go-etcd-storage` 与 `go-redis-storage` 会给**记录本身**挂上介质自己的服务端计时器，
到期由介质删除，不再只靠"客户端写进记录的绝对时间戳"：

| 介质 | 机制 | 默认 | 关键代码 |
|------|------|------|----------|
| etcd | 记录级 `clientv3.Lease`，`Put WithLease` 与 CAS 同一 `Txn`；`LeaseTTL` 0=只给 `LockCount>0` 的记录挂、>0=全部、<0=关闭 | held-only | `go-etcd-storage/etcd_lease.go`、`etcd_storage.go` |
| Redis | Lua 里 `PEXPIRE`/`PERSIST`（`createScript`/`updateScript`/`batchScript`），剩余毫秒用 Redis `TIME` 计算 | 开启 | `go-redis-storage/redis_storage.go` |

口径（四句话）：

1. **租约按"整租期"派生，不是按剩余租期**：`TTL = max(剩余租期, 记录租期长度[, RecordTTLGrace]) + slack`，
   即"距这一次写入至少再活一个完整租期"。删除点永远是"最后一次写入之后一个租期"，
   数学上晚于记录自己声明的到期点（宁晚勿早的严格形式）。之所以不能只用剩余租期：
   那样每次写入都会把记录截到自己的到期点，到期那一刻别人的接管写落在租约删除之后，
   记录已不存在——核心会走 `lockNotExists` 把版本号写回 1，fencing 令牌回退；
   队列元素被认领后超过一个小租期没重写，会连同 payload 一起消失
   （2026-12-29 实测：`go-storage-lock-coordination` 的 T5 队列语义在 Redis 上因此失败，
   改成本规则后 PASS）。etcd 的 `LockBeginTime` 就是租期起点；Redis 记录不带它，
   因此以 `RecordTTLGrace`（默认 60s）作下限。

2. **到期删除是真实删除**：存储层能做的只有兜底——持有者崩溃或被长暂停、且无人续租时，
   介质替它把记录清掉，其它参与者不必再靠自己的壁钟判断。上层照 `D2` 处理"记录消失"。

3. **不做权威**：墓碑必须保留（fencing 版本严格递增，`lockRollback`/`unlockReleaseByTombstone`
   写 `LockCount=0` 记录）、等待队列元素与计数器/限流把状态编码在 `LockCount`/`Extra`
   （`queue_record.go:44-47`），这些记录**必须活过租约点**——若让 TTL 直接过期删掉它们，
   `D4`、队列与计数器的语义全部崩掉。所以默认只给 `LockCount>0` 的记录挂租约。

4. **能力自述**：`storage.LeaseBinder`（`go-storage/lease_binder.go`）是可选接口，
   只有声明 `BindRecordLease()==true` 的介质才算具备；未实现的介质可被
   `storage.CheckLeaseBinding` 判为 `ErrLeaseBindingUnsupported`，调用方据此决定是否还要
   自己设时钟护栏。

### 非原子删除的后果（40 个后端）

没有 `AtomicDelete` 的后端释放都降级为写墓碑（`UpdateWithVersion` 写 `LockCount=0`）。
**互斥性不受影响**，只是记录会一直留到 `Sweep` 清理。这正是 `LockCount==0`
记录存在的原因，也是 `fencing token` 不回退的保证。


---

## 二、`go-storage-lock` 核心能力

| 能力 | 入口 |
|------|------|
| 独占锁、重入 | `NewStorageLock` / `Lock` / `TryLock` / `UnLock` |
| 读写锁 | `RLock` / `TryRLock` / `RUnLock` / `WLock` / `TryWLock` / `WUnLock` |
| 读升级/写降级 | `TryUpgrade` / `Downgrade` |
| 租约与续期 | `Renew` / `TTL` / `BeginLease` |
| 看门狗自动续租 | `StorageLockOptions.DisableWatchDog`（默认开启） |
| 状态观测 | `Inspect`（含 `Waiters`、写意图）、`Waiters`、`GetOwner`、`IsLocked` |
| fencing token | `GetFencingToken` |
| 回调式持锁 | `WithLock`（丢锁时取消业务 ctx，`ErrLockLost`） |
| 元数据 | `NewStorageLockWithMetadata` / `AttachMetadata` |
| 跨实例订阅 | `Subscribe` / `Unsubscribe`（靠 `LockWatchable` 类型断言订阅存储变更；仅 etcd/Redis 为原生通知，其余为 500ms 轮询） |
| 跨进程公平队列 | `Fair: true`、`FairLock`、`fair_waiter_lifetime.go`（`Until` 截止 + 剔除） |
| 多锁全有全无 | `MultiLock`（需存储声明 `AtomicBatch`；`go-memory-storage`、`go-etcd-storage`（单 `Txn`）、`go-redis-storage`（单 Lua）满足，其它介质创建即被拒） |
| 选主 | `LeaderElection.Campaign` / `Resign` / `Leader` / `Observe` / `IsLeader`；失主（记录删除或被接管）时由 `OnLockLost → markLost` 清身份并向 `Observe` 推空值（`NewLeaderElectionWithOptions` 可注入租约参数） |
| 清单查询 | `ListLocks` / `ListHeldLocks` / `CountLocks`（支持 `prefix`；**`ListHeldLocks` 仍用本机 `time.Now` 判租约**，见差距清单 P0-5） |
| **墓碑/僵尸清理** | `Sweep` / `SweepStale` / `SweepRunner`（默认只删超保留期墓碑） |
| **进程内指标** | `LockMetrics`：计数 + `AcquireLatency` / `WaitDuration` 固定桶直方图 |
| 本地进程内排队 | `LocalOrderedLock`（不提供跨进程公平，勿与 `Fair` 混淆） |

指标是低基数设计：`LockMetrics` 只按事件类型计数与分桶，不记录 lock id、owner 或 IP。

---

## 三、`go-storage-lock-coordination` 协调原语

| 原语 | 构造函数 | 说明 |
|------|----------|------|
| 信号量 | `NewSemaphore` | 固定容量 permit，每个 permit 是独立租约 |
| 选主 | `NewLeaderElector` | 长持型选主（与核心 `LeaderElection` 一次性竞选互补） |
| 限流 | `NewRateLimiter` | 分布式令牌桶 |
| 队列 | `NewQueue` | 可见性超时队列，消费者崩溃后条目自动回可见 |
| 延迟队列 | `NewDelayedQueue` | 按条目 `ReadyAt` 延迟可见（退避重试） |
| 一次性任务 | `NewOnceTask` | 集群内恰好执行一次 |
| 计数器 | `NewAtomicLong` | 分布式原子长整型 |
| 有序组合锁 | `NewOrderedCompositeLock` | 固定顺序联锁，避免死锁 |

---

## 四、服务端与客户端

| 组件 | 仓库 | 已具备 |
|------|------|--------|
| HTTP API | `storage-lock-http-api` v0.3.0 | 租户/命名空间前缀隔离、按 IP/租户限流（429 + `Retry-After`）、`/metrics`、`/admin/sweep`（token 鉴权）、后台清理、`/health` |
| gRPC API | `storage-lock-grpc-api` | **可运行的 gRPC 服务**：`lock_service.proto` + `gen/locksvc` 入库，`NewGRPCServer` 提供 `Acquire/Renew/Release/ListLocks/GetLock`，读锁与共享持有可用，`status.Error` 按 `grpcCodeFor` 映射；bufconn 端到端测试 5 条。同时保留命名空间隔离、按租户/owner 限流、`Inspect`/`List`/`Sweep`、可选 `/metrics`、后台清理 |
| Cloud API | `storage-lock-cloud-api` | HMAC 租户模型、签名发现文档、多节点共用存储 |
| CLI | `storage-lock-cli` v0.2.5 | 16 个 `skills` 子命令 + 存储无关后端选择 + 单行 JSON 契约 |
| Agent skills | `go-storage-lock-skills` | 5 个 SKILL.md（lock / with-lock / leader-election / semaphore / coordination） |
| 指标导出 | `go-storage-lock-prometheus` v0.2.1 | `LockMetrics` → Prometheus；`ratelimit`；`servermetrics`（HTTP/gRPC 中间件、低基数标签） |
| 追踪 | `go-storage-lock-otel` | OpenTelemetry span |
| 审计 | `go-storage-lock-auditlog` | 事件写入审计日志 |
| 示例 | `go-storage-lock-example` | `quick_start`、各后端、`http_gateway`、**`observe`（指标+等待者+清理）** |

CLI 直接支持的后端（`--storage` 可选值，含 `-storage` 全名与简称，共 11 个）：
`cloud` `firebase` `mariadb` `memory` `mongodb` `mysql` `postgresql` `redis`
`sqlserver` `sqlite3` `tidb`

> `firebase` 在 CLI 里可以选，能读写锁记录，但**建锁会被核心库拒绝**：它
> `Capabilities()` 返回空（见上文"不能直接建锁的 4 个后端"）。这是刻意保留的通道，
> 用于观察/清理历史记录。

### CLI 的 16 个 skills 子命令

`lock` `renew` `unlock` `status` `with-lock` `leader-election` `semaphore`
`semaphore-release` `rate-limit` `rw-lock` `once` `queue` `delayed-queue`
`counter` `observe` `sweep`

每个命令只写一行 JSON，调用方按 `success` / `status` 分支，不解析错误文本。
`status` 的 `waiters` 是数组（`owner_id`/`mode`/`since`/`until`），另带 `waiter_count`。

---

## 五、明确不做

| 项 | 理由 |
|----|------|
| RedLock / 多副本 quorum | 分区、异步复制、进程暂停下无法证明线性一致 ownership |
| 物理删除墓碑当"强制解锁" | 会让 fencing token 回流、产生 ABA |
| 用 `LockCount`/重入计数表达信号量 | 单记录只有一个 owner 与重入深度，表达不了槽位集合；用 `coordination.Semaphore` |
| 无 CAS 的介质宣称可用 | `go-firebase-storage` 的 `Capabilities()` 已如实返回空、`go-bos-storage` 不声明 `CAS`，核心库都会拒绝 |
| 把"轮询 Watch"写成"原生变更通知" | 只有 etcd/Redis 是原生推送；`Capabilities()` 里的 `Watch` 只承诺"能检测变更并唤醒"，不承诺推送方式 |
| 多语言绑定能力 | Java/Python `acquire` 已支持 `mode`/`ttl`/`wait`/`fair`；仍无事件流（SSE）接口 |
| 倒计时闩 / 栅栏 / 条件变量 | 单 owner + 重入计数模型表达不了参与者集合、屏障代际与 broken 状态（`go-storage-lock-coordination/README.md:20`） |

---

## 六、维护约定

- 改能力声明 → 重跑 `scripts/verify_capabilities.py` 并更新本文数字。
- 新增后端仓 → 必须实现 `Capabilities()` 并如实声明；缺 CAS 就不要声明 CAS。
- 新增核心 API → 同时更新 `go-storage-lock/CHANGELOG.md` 与本文"核心能力"表。
- 历史报告不要改结论，只在文首加指向本文的提示。
- 后端实现的逐条结论在 `go-storage/REVIEW_BACKENDS.md`，两者数字必须同步。
- 已知限制（跨仓不改）：`ReliableTime` 在无服务端时钟的介质上靠本机时间代偿、
  SQL 家族 `GetTime` 仅秒级、
  `List` 迭代器无法携带单条坏记录的错误（`sweep` 等四个调用方也不检查）；
  详见 `REVIEW_BACKENDS.md` §3 与 §7。

---

## 七、抽象层与封装层审查结论（T2~T4）

逐条结论都在 `go-storage/` 下的审查文档里，本节只放"用户选型要看的那几条"。

| 主题 | 结论 | 详见 |
|------|------|------|
| `Storage` 接口 10 个方法 + 5 个能力位 | 合格：能力自述与实现一致（53 后端逐个核过），错误哨兵统一（`ErrLockNotFound` / `ErrVersionMiss` / `ErrLockAlreadyExists` / `ErrLockBusy`） | `REVIEW_CONTRACTS.md` §2、`REVIEW_BACKENDS.md` §2 |
| SQL 公共基类（`go-sql-based-storage`） | 合格：条件更新/Create 冲突/缺行语义三处口径统一；`Capabilities()` 只声明 CAS+ReliableTime+Watch，不虚标 `AtomicDelete` | `REVIEW_FACTORY_AND_LOCKS.md` §1 |
| `go-sqldb-storage` 工厂分发 | 只识别 mysql/pq/mssql/sqlite3 四种 `*sql.DB` 驱动；oracle/db2/sybase 等**必须**走各自 storage 构造，不要塞给这个工厂 | `REVIEW_FACTORY_AND_LOCKS.md` §2 |
| 26 个 `go-*-locks` 便利封装 | 都是薄封装，不自行降低一致性要求；时间源可注入（`SetDefaultTimeProvider` + `*WithStorageOptions` 入口），8 个此前缺透传入口的仓已补 | `REVIEW_FACTORY_AND_LOCKS.md` §3、§5 |
| 时间源口径 | 默认时间源与 `StorageLockOptions.TimeProvider` 是**两个不同入口**：前者进 Storage（决定墓碑/租约时间戳基准），后者进锁算法。Sweep 用的是 `storage.GetTime`，所以"时间源要可控"必须落到 Storage 层 | `REVIEW_FACTORY_AND_LOCKS.md` §5.1 |
| 遗留（不影响互斥，影响运维语义） | 工厂 `Shutdown` 关闭连接三向不一致（固定 sqldb 管理器关 `*sql.DB`；gorm/xorm 管理器空实现；S3 系只清引用）；`HealthCheckable` 实测 **25 个仓**可用（2027-01-02 复核）：11 个仓直接定义 `Health(ctx) error`（cassandra/etcd/filesystem/leveldb/mariadb/memory/mongodb/redis/sqlite3/tidb/zookeeper），SQL 基类 `go-sql-based-storage` 的实现被 13 个嵌入仓继承（access/dameng/db2/firebird/mysql/oceanbase/oracle/percona/postgresql/snowflake/sqlserver/sybase/teradata）；契约测试 `go-storage-lock-test/backends/health_contract_test.go`。HTTP API `/health` 对实现了的后端回 200 + 后端名，未实现的仍回 503 + `health_storage=unsupported` | `REVIEW_FACTORY_AND_LOCKS.md` §3.2、§7；`go-storage-lock-test/docs/ops/SEMANTICS_MATRIX.md` 第〇节 |

### 语义套件实测覆盖（2026-12-25）

真实介质 + 本地介质一起跑 `go-storage-lock-test` 的六套语义用例（互斥/可重入/租约过期/
看门狗续租/并发竞争/非持有者解锁/读写锁/写意图/升级降级/订阅/公平队列/所有权/fencing/
墓碑/生命周期/观测 API），每个后端 **34 个子用例**：

| 介质 | 结果 | 用时 |
|------|------|------|
| Redis 7（原生 Pub/Sub Watch） | PASS | 12.18s |
| LevelDB（文件） | PASS | 11.78s |
| etcd v3.5（原生 Watch） | PASS | 12.66s |
| MySQL 8 | PASS | 12.62s |
| PostgreSQL 15 | PASS | 12.79s |
| memcached 1.6（无服务端时钟，注入本机时间源） | PASS | 12.04s |
| ZooKeeper 7.4 | PASS | 12.71s |
| MongoDB 7 | PASS | 12.42s |
| memory / filesystem / sqlite3（根模块 `TestLocalBackends`） | PASS | 37.82s（三个后端串行） |

8 个服务后端 = 272 个子用例全过（`integration` 模块，`-run` 八个 Test 名，退出码 0）。
未覆盖（本机无实例或缺镜像）：S3 族（需 minio）、Cassandra、DynamoDB、OSS/OBS/BOS、HDFS 系、
RocksDB（需 `librocksdb`）、LedisDB（镜像已下线）；它们的实现细节结论见 `REVIEW_BACKENDS.md`。

> 跑法：`cd go-storage-lock-test/integration`，用工作区模式（`GOWORK=<workspace>/go.work`，
> 该嵌套模块的 `go.sum` 在 `.gitignore` 里、只靠工作区解析依赖），按
> `STORAGE_LOCK_*` 环境变量指向实例，`go test -run 'Test<介质>StorageLockSemantics' .`。
