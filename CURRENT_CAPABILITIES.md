# 当前能力清单

> **本文件是"现在有什么"的唯一入口。** 判定日期 2026-12-24。
> 所有数字都由 `scripts/verify_capabilities.py` 从源码核对生成，不引用旧报告：
>
> ```bash
> python3 scripts/verify_capabilities.py --workspace /path/to/storage-lock
> ```
>
> 仓库里的 `COVERAGE_*REPORT.md`、`分布式锁能力与业界上限对照.md`、
> `DISTRIBUTED_COORDINATION_IMPLEMENTATION_REPORT.md` 都是**历史审计记录**，
> 只作溯源参考，结论以本文件与源码为准。

## 一句话结论

核心锁原语完备（独占/读写/公平队列/看门狗/fencing/墓碑/清理/指标）；
协调原语（信号量、选主、限流、队列、once、计数器、原子长整型）在
`go-storage-lock-coordination`；服务端（HTTP/gRPC/Cloud）、CLI 与 Agent skills 已对齐
多租户、限流、指标与清理。**不实现 RedLock**（理由见 `go-storage-lock/README.md` 能力边界）。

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
| 直接实现 | 35 |
| 条件能力（能力随注入的 `TimeProvider` 增减） | 2（`go-berkeleydb-storage`、`go-hbase-storage`） |
| S3 兼容包装（内嵌 `go-s3-storage`） | 16 |
| **声明 `CAS` + `ReliableTime`，核心库允许建锁** | **50** |
| 声明 `AtomicDelete`（释放走条件删除而非墓碑降级） | 14 |
| 声明 `AtomicBatch`（支持 `MultiLock` 全有全无） | 1（`go-memory-storage`） |
| 声明 `Watch`（原生变更通知，等待可被唤醒） | 52 |

### 允许建锁的 50 个后端

`access` `bos` `cassandra` `ceph` `dameng` `db2` `dynamodb` `etcd` `fastdfs`
`filesystem` `firebird` `glusterfs` `hdfs` `http` `juicefs` `kodo` `ks3` `kv`
`ledisdb` `leofs` `leveldb` `mariadb` `memcache` `memory` `minio` `mongodb`
`moosefs` `mysql` `object-based` `obs` `oceanbase` `oracle` `oss` `percona`
`postgresql` `qingcloud-object` `redis` `riak-s2` `rocksdb` `s3` `snowflake` `sqlite3`
`sqlserver` `sybase` `teradata` `tidb` `us3` `uss` `zenko` `zookeeper`
（前缀统一 `go-`，后缀统一 `-storage`）

### 不能直接建锁的 3 个后端

| 后端 | 缺什么 | 什么时候能用 |
|------|--------|--------------|
| `go-berkeleydb-storage` | 默认没有 `ReliableTime`：没服务端时钟 | 注入经过验证的 `TimeProvider` 后可用 |
| `go-hbase-storage` | 同上 | 同上 |
| `go-firebase-storage` | 无 `CAS`（`UpdateWithVersion` 是 GET 再 PUT，有竞态窗口）；无 `ReliableTime`；无 `Watch` | **不可用作锁后端**，`NewStorageLock` 会直接拒绝 |

> 能力是接口自述，不是证明。跨主机使用前必须按 `go-storage-lock/README.md`
> 的部署约束逐实现、逐拓扑验证（复制、故障切换、时钟）。

### 14 个非原子删除的后果

`Object` 类（S3/OSS/OBS/BOS 等）没有条件删除，释放降级为写墓碑
（`UpdateWithVersion` 写 `LockCount=0`）。**互斥性不受影响**，只是记录会一直留到
`Sweep` 清理。这正是 `LockCount==0` 记录存在的原因，也是 `fencing token` 不回退的保证。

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
| 跨实例订阅 | `Subscribe` / `Unsubscribe`（有 `LockWatchable` 时走存储原生 Watch） |
| 跨进程公平队列 | `Fair: true`、`FairLock`、`fair_waiter_lifetime.go`（`Until` 截止 + 剔除） |
| 多锁全有全无 | `MultiLock`（需存储声明 `AtomicBatch`） |
| 选主 | `LeaderElection.Campaign` / `Resign` / `Leader` / `Observe` |
| 清单查询 | `ListLocks` / `ListHeldLocks` / `CountLocks`（支持 `prefix`） |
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
| gRPC API | `storage-lock-grpc-api` v0.2.0 | 命名空间隔离、按租户/owner 限流（`ResourceExhausted`）、`Inspect`/`List`/`Sweep`、可选 `/metrics`、后台清理 |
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

> `firebase` 在 CLI 里可以选，能读写锁记录，但**建锁会被核心库拒绝**：它不声明
> `CAS`（见上文"不能直接建锁的 3 个后端"）。这是刻意保留的通道，用于观察/清理历史记录。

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
| 无 CAS 的介质宣称可用 | `go-firebase-storage` 已如实只声明 `AtomicDelete`，核心库会拒绝 |

---

## 六、维护约定

- 改能力声明 → 重跑 `scripts/verify_capabilities.py` 并更新本文数字。
- 新增后端仓 → 必须实现 `Capabilities()` 并如实声明；缺 CAS 就不要声明 CAS。
- 新增核心 API → 同时更新 `go-storage-lock/CHANGELOG.md` 与本文"核心能力"表。
- 历史报告不要改结论，只在文首加指向本文的提示。
