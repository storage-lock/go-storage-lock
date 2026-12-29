# 发布决策：storage-lock 分布式锁生态对外发版判定

- 日期：2026-12-30
- 状态：**已发布（2026-12-30 所有者授权后执行完成）；本文保留判定时的原始证据，执行结果见 [发布记录](2026-12-30-RELEASE_RECORD.md)**
- 配套文档：[发布计划（分层/tag 顺序/回滚）](2026-12-30-RELEASE_PLAN.md)、[发布自检脚本](../../scripts/release-check.sh)、[能力边界（为什么不做什么）](../../DISTRIBUTED_LOCK_GAP_ANALYSIS.md)
- 一句话结论：代码与依赖图已就绪、全介质语义验证与跨语言冒烟已实跑通过。判定当时唯一硬阻塞是 `go-storage-lock-coordination` 的新接口 `AdoptPermit/AdoptRun` 还没打 tag（导致 `storage-lock-http-api`/`storage-lock-cloud-api` 在 `GOWORK=off` 下编译失败）；**该阻塞已于 2026-12-30 所有者授权后解除并完成全生态发布**，实测 `--build-only` 连续 3 轮 PASS=408 FAIL=0，见[发布记录](2026-12-30-RELEASE_RECORD.md)。

---

## 1. 发布范围分级

按「能否对外承诺」把生态切成三级。这不是按仓数切，而是按**外部用户真正会装的那部分**切。每一级都写清成熟度与对应证据，读者不必再翻任务记录。

### A 级：可立即对外发布（已具备完整证据）

| 范围 | 仓 | 发布物 | 成熟度 | 证据 |
|---|---|---|---|---|
| 锁语义核心 | `go-storage`、`go-utils`、`go-events`、`go-storage-lock` | Go module（tag） | 7 套语义套件全 PASS | §2.1 |
| 关系型/缓存/协调后端 | `go-redis-storage`、`go-etcd-storage`、`go-mysql-storage`、`go-postgresql-storage`、`go-mongodb-storage`、`go-memcache-storage`、`go-leveldb-storage`、`go-rocksdb-storage`、`go-sqlite3-storage`、`go-zookeeper-storage`、`go-kv-http-storage` | Go module（tag） | 同一套语义用例在**真实服务**上跑通，连续 3 轮无失败 | §2.1 |
| 对象存储后端 | s3 家族（`go-s3-storage` 及各厂商继承仓） | Go module（tag） | 本地 fake-s3 端点（条件 PUT `If-Match`/`If-None-Match` 原子）上 35 用例 PASS；软容量，真实桶需用户自测 | §2.1、§5.2 |
| 跨语言 HTTP 服务 | `storage-lock-http-api` | Go binary | Python + Java 客户端冒烟 PASS | §2.2 |
| 免注册云锁服务 | `storage-lock-cloud-api` | Go binary / Docker | Python `CloudLock` 全流程（含互斥、续租、fencing、接管）PASS | §2.2 |
| 命令行 / Agent skills | `storage-lock-cli`、`go-storage-lock-skills` | goreleaser 二进制 + SKILL.md | 15 个命令的 JSON 契约与回归，Release 匿名可下载 | §2.4 |
| 端到端可用性 | 任意第三方 | `go get` | `GOWORK=off` + 只用已发布 tag 的独立模块构建并跑通最小锁例子 | §2.3 |

### B 级：可以发，但必须在 README / Release Notes 标注限制

| 范围 | 限制 | 处理 |
|---|---|---|
| `go-ledisdb-*` | 依赖的上游 `ledisdb/ledisdb:latest` 是 2017 年 Go1.9 构建；EVAL 一次脚本内部 panic 后该进程的脚本状态被永久污染，后续 EVAL 全部断连 | 语义正确（单跑 `ok 22.4s`）；发布标注「需较新 LedisDB 构建，或确保容器可自动重启」，docker 栈配 `restart: always` |
| s3 家族 | 只用 fake-s3 验证，**未对各家真实云对象存储跑**；能力依赖「条件 PUT 原子性」这一厂商前提 | README 标注依赖条件 PUT 原子性；推荐用户用 MinIO/真实桶自测一次 |
| `storage-lock-cloud-api` 单节点 | endpoints 发现需要多节点配置；单节点 `/api/v1/endpoints` 返回 404，客户端已回退自身地址 | 文档写清单节点/多节点两种部署形态 |
| `storage-lock-http-api` 锁接口 | 租户鉴权**只在运维端点**上；锁读写接口本身无鉴权，多租户靠路径前缀拆分 | README 写明安全边界落在反向代理；对外部署必须挂反代 |
| Java/Python 客户端 | 本轮 cloud-api 冒烟以 Python 为主；Java 走同一 HTTP 契约（http-api 上有 Java 证据） | Release Notes 写明覆盖范围；cloud-api 的 Java 冒烟建议发布后补一条 CI |

### C 级：暂不对外

| 范围 | 原因 | 何时能转正 |
|---|---|---|
| `go-storage-lock-coordination` 新接口（`AdoptPermit`/`AdoptRun`） | 已实现并提交，但**未打 tag**（当前 `v0.2.0` 不含），直接导致 http-api / cloud-api 在外部视角编译失败 | 见 §4 B1：授权打 `v0.3.0` 即转正 |
| SQL 方言仓（firebird / sybase / teradata / snowflake / dameng / access / oracle / db2 / sqlserver） | 已修列名/时间戳/MERGE 类缺陷，但**无真实数据库实例验证**，只有构建 + 单测 | 有真实实例做一轮语义验证后转 A |
| 国内对象存储（obs / oss / bos / cos / us3） | 条件写能力按厂商 SDK 差异处理，未经真实桶验证 | 同上 |

---

## 2. 让「A 级」成立的证据链（逐条可复核）

### 2.1 #1 全介质语义验证

测试框架：`go-storage-lock-test`，7 套语义套件（基础锁/读写锁/公平队列/公平锁/所有权/生命周期/原子批），由 `integration/semantics_test.go` 串联，每个后端唯一 lockId，**只通过底层存储共享状态**（证明语义来自存储而非进程内存）。

真实服务（本轮 docker 起的 `t5-*` 容器，全部 Up）：redis 26390、etcd 26388、mysql 23307、postgresql 25444、mongodb 27018、memcached 21211、ledisdb 26381、zookeeper 22181、fake-s3 9000。

- 本地后端（memory/filesystem/sqlite3）`STORAGE_LOCK_TEST_LEASE=8s go test ./...` → `ok … 62.2s`；validate 连续 3 轮 `ok … 64.631s / 62.087s / 63.239s`（`/tmp/t5-validate{1,2,3}.log`）
- 全介质 `go test .`（integration 模块，12 个后端 + s3 族）连续 **3 轮全绿**，`--- FAIL` 计数 0、无 SKIP：
  `/tmp/t5-round1.log` → `ok … 330.013s`；`/tmp/t5-round2.log` → `ok … 324.447s`；
  `/tmp/t5-round3.log` → `ok … 345.470s`（`/tmp/t5-3rounds.out` 三行 `round{1,2,3} rc=0`）。
  每轮开跑前 `docker restart t5-ledisdb-1` 以避开上游镜像的 EVAL 状态残留（见 §5.1）。
- 单介质补测：sqlite3 套件（含此前整片 `database is locked (5)` 的 ReadLockContention/FairQueue）修复后 `ok … 15.6s`；ledisdb 套件 `ok … 22.4s`
- 本轮同时修复的两个真实缺陷（不是测试问题）：
  - `go-sqlite3-storage` 未给 DSN 设并发参数：`modernc.org/sqlite`（纯 Go，CLI/发行二进制用的正是它）**默认 busy_timeout=0**，写竞争立刻 `SQLITE_BUSY`。现统一追加 `_journal_mode=WAL&_busy_timeout=5000&_synchronous=FULL&_txlock=immediate`，且不覆盖调用方显式配置。
  - 语义用例的租期硬编码 3s：高负载/CI 机器上余量不足导致 flaky。现统一走 `framework.TestLockOptions` 基线，可用 `STORAGE_LOCK_TEST_LEASE=8s` 整体放大时间线（语义不变）。

### 2.2 #2 跨语言冒烟

- `storage-lock-http-api`：`go test -run '^TestCrossLanguageClients$' -v ./admin/` → `python client: PY-OK`、`java client: JAVA-OK`，`PASS (4.38s)`。同一进程起 HTTP 服务 + 共享存储 + 两租户隔离。
- `storage-lock-cloud-api`：用**当轮源码**重建的真实二进制 `/tmp/t5-bin/cloud-api-new --addr 127.0.0.1:28080 --data empty --default-ttl 30s`，Python `client.py` 走完（`/tmp/t5-cloud-smoke-final.log`）：
  `A acquire fencing=1` → 同租户 `B acquire` → `LockBusy` → 跨租户同名锁各自成立（按租户分命名空间）→ `renew fencing=2` → `inspect` owner 正确 → `list_locks` 含该锁 → `release` → `B 接管 fencing=4 > 1` → `CLOUD-SMOKE-OK`。`curl /health` → `{"status":"ok"}`。
  期间修掉两个真实缺陷：自定义 secret 路径落在 `/tmp`（非属主）时 `os.chmod` 抛 `PermissionError` 导致客户端起不来 → `_chmod_own_only`；`--data empty`（文档写明的「仅内存」约定）此前只认空串，按文档传 `empty` 会去建一个名为 `empty` 的 SQLite 文件，CGO_ENABLED=0 构建里没有 sqlite3 驱动直接 fatal → 现与空串等价走 memory storage（`TestOpenStorageEmptyMeansMemory` 覆盖 `""`/`"  "`/`"empty"`/`" empty "`）。

### 2.3 #3 外部用户视角可安装

`/tmp/t5-external/minimal`（`GOWORK=off`，无本地 replace，`require` 只指向已发布 tag）：

```
require github.com/storage-lock/go-memory-storage v0.1.0
require github.com/storage-lock/go-storage-lock  v0.3.2
```

`go mod tidy` + `go build` + 运行输出：

```
owner-a 持锁成功，栅栏令牌=1
owner-b 抢占失败（ErrLockBusy），互斥生效
owner-b 接管成功，栅栏令牌=4 > 1
EXTERNAL-MINIMAL-OK
```

### 2.4 CLI / skills

`storage-lock-cli` 15 个命令的 JSON 契约与 SKILL.md 已在 T4 落地；goreleaser + Actions 链路（`v0.2.3` 首版）已验证可匿名下载 Release。

---

## 3. 发布判定（go/no-go 清单）

| 检查项 | 结论 | 依据 |
|---|---|---|
| 核心锁语义正确 | **GO** | 12 + 后端 × 7 套语义全 PASS，连续 3 轮无失败 |
| 外部用户可 `go get` | **GO** | §2.3 |
| HTTP/Cloud 服务可跑 | **GO** | §2.2 |
| 依赖图无伪版本 / 无 replace | **GO** | `release-check.sh --checks-only`：PASS=306 FAIL=0 |
| 全仓 `GOWORK=off` 构建 | ~~**NO-GO（2 仓）**~~ → **GO（B1 解除后实测 PASS=408 FAIL=0，连续 3 轮）** | `FAIL|storage-lock-cloud-api|sem.AdoptPermit undefined`、`FAIL|storage-lock-http-api|…AdoptPermit undefined`，根因 B1（§4） |
| 跨语言仓有 CI | 部分 | java/python/skills 本轮已补 CI 且本地 3/5/5 全 PASS |

**总判定：除 B1 外全部 GO。** B1 解决后（coordination 打 tag + 两服务 go.mod 指过去），全表转 GO，A 级即可对外发版。

> 7·执行结果：B1 已于 2026-12-30 解除，全表转 GO 并已完成对外发布，详见 [发布记录](2026-12-30-RELEASE_RECORD.md)。

---

## 4. 唯一硬阻塞 B1 与发布步骤

### 4.1 B1：`go-storage-lock-coordination` 需要一次 tag

- 当前 tag：`v0.2.0`（`git describe` = `v0.2.0-5-g291d79f`）；之后有 3 个提交（`feat: add AdoptPermit/AdoptRun…`、gofmt、CHANGELOG）。
- 失败表现（`GOWORK=off`，严格外部视角）：

```
storage-lock-http-api/admin/coordination.go:353:22: sem.AdoptPermit undefined
storage-lock-cloud-api/coordination.go:463:22:      sem.AdoptPermit undefined
```

- 为什么这里停下：打 tag 与推 release 是**对外发布**动作，按约定需用户明确授权，不在本轮自行执行。

**B1 已解除（2026-12-30，所有者授权后）**：`go-storage-lock-coordination` 已发 `v0.3.0`，
`storage-lock-http-api`（→ v0.4.0）与 `storage-lock-cloud-api`（→ v0.3.0）的 go.mod 已指向它；
全量 `--build-only` 连跑 3 轮均 PASS=408 FAIL=0。实际发布的 95 仓 tag 清单与分层顺序见
[2026-12-30-RELEASE_RECORD.md](2026-12-30-RELEASE_RECORD.md)。

### 4.2 发布步骤（与 `scripts/release-check.sh` 逐个对应）

下表每一步的「自检命令」都是工作区根目录 `scripts/release-check.sh` 的真实参数（`--list-only` / `--checks-only` / `--build-only` / `--test-only` / `--repos a,b,c`），不是另写的一套流程。

| 步 | 动作 | 自检命令（必须 FAIL=0 才进下一步） |
|---|---|---|
| 0 | 确认范围与层级 | `bash scripts/release-check.sh --list-only` |
| 1 | 给 `go-storage-lock-coordination` 打 `v0.3.0`（feat，无破坏性变更） | `bash scripts/release-check.sh --repos go-storage-lock-coordination --checks-only` |
| 2 | 两个服务仓 `go.mod` 把 require 指到该 tag | `bash scripts/release-check.sh --repos storage-lock-http-api,storage-lock-cloud-api --build-only` |
| 3 | 其余 tag 后有新提交的仓，按 [RELEASE_PLAN.md §3](2026-12-30-RELEASE_PLAN.md) 的 L0→L8 顺序重打；每层推完确认 GOPROXY 可拉再进下一层 | 每层 `bash scripts/release-check.sh --repos <该层仓清单> --build-only` |
| 4 | 全量前置检查 | `bash scripts/release-check.sh --checks-only` |
| 5 | 全量外部视角构建 | `bash scripts/release-check.sh --build-only` |
| 6 | 有真实介质的仓跑测试（无介质的仓会 FAIL，属预期） | `bash scripts/release-check.sh --test-only` |
| 7 | 发布后复验外部可安装（§2.3 的 minimal 例子，删 `go.sum` 后用新 tag 重跑） | `GOWORK=off go mod tidy && go build` |

### 4.3 回滚预案

- 单个仓：`git tag -d <tag>` + `git push origin :refs/tags/<tag>`（**仅当该 tag 未被下游拉取**）；已被拉取时发修订版修正，不删 tag（删了会让下游 `go.sum` 校验失败）。
- 服务二进制：保留上一版镜像/二进制，按 tag 回退部署。
- CLI：goreleaser 产出的 Release 保留历史版本，回退时重新下载上一版二进制即可。

---

## 5. 已知限制（对外发布时必须写进 README / Release Notes）

1. **LedisDB 上游镜像陈旧**：语义正确，但上游 EVAL 缺陷会在脚本出错后污染进程，需可重启的部署形态。
2. **s3 家族**只对 fake-s3 端点验证，各厂商真实桶的条件写原子性需用户自测。
3. **租期下限 3s**，刷新间隔必须 < 租期，且余量 ≥ max(1s, 租期/3)；`SkipLeaseMarginCheck` 可显式跳过（自担风险）。
4. **SQL 方言仓 / 国内对象存储**未经真实实例语义验证，仅有构建 + 单测证据。
5. **单节点 cloud-api** 无 endpoints 发现（返回 404，客户端已回退）。
6. **Java/Python 客户端**本轮的 CloudLock 冒烟以 Python 为主；Java 走的是同一 HTTP 契约（http-api 上有 Java 冒烟证据），cloud-api 的 Java 冒烟建议发布后补一条 CI。
7. **http-api 锁接口无鉴权**：安全边界落在反向代理，对外部署必须挂反代。

---

## 6. 明确拒绝的能力（逐条写理由）

这一节不是「还没做」，而是**按其记录模型与一致性前提决定不做**。拒绝口径与 `README.md:39/41`、`DISTRIBUTED_LOCK_GAP_ANALYSIS.md:85-86` 保持一致，对外文档直接引用同一套理由。

| 能力 | 结论 | 理由 | 替代方案 |
|---|---|---|---|
| **RedLock / 多副本 quorum** | 明确拒绝 | 多个独立后端的 quorum 成功，在分区、异步复制、进程暂停、时钟与延迟不确定时**无法证明线性一致的 ownership**。锁失效模式是「两个节点都认为自己持锁」，不能用概率抵消 | 单一强一致后端，或共识租约（etcd/ZK）；锁服务失联按不可用处理，不拿缓存/异步副本旧状态当授权 |
| **倒计时闩（CountDownLatch）** | 明确不做 | 锁记录模型是「单个 owner + 重入计数」，表达不了参与者集合、幂等 countDown、屏障代际与 broken 状态——硬塞会把记录变成另一个数据结构 | 需要参与者集合时用 `go-storage-lock-coordination` 的队列/计数器原语组合 |
| **栅栏（Barrier）** | 明确不做 | 栅栏需要「代际 + 全员到达 + 自动下一代」，单记录无代际概念；且 fencing token 的单调递增防 ABA 语义与栅栏代际冲突 | 用 coordination 的同代计数器 + 队列在业务层实现屏障 |
| **条件变量（Condition Variable）** | 明确不做 | 条件变量是**进程内**等待/唤醒机制；直接暴露成「存储版 condvar」会给出「唤醒不丢」的错误预期 | 进程内用 Go 原生；跨进程用 `Subscribe` / 队列 |
| **跨 key 原子锁** | 不做（有边界实现） | 大多数介质没有多 key 事务；`OrderedCompositeLock` 是**按序加锁**不是跨 key 原子，宣称原子会诱导用户放弃资源侧 fencing 校验 | `OrderedCompositeLock` + 资源侧 fencing token 校验 |
| **把闩/信号量塞进核心 `go-storage-lock`** | 拒绝并入 | 核心只做锁；这些原语需要参与者集合与持久状态，已独立成 `go-storage-lock-coordination`，混进核心会让锁记录模型膨胀 | 直接用 coordination 包 / 服务端点 |
| **HTTP 锁接口内置租户鉴权** | 当前不做 | 锁接口要保持最小、兼容既有客户端；鉴权边界设计成反代职责（**这是对外部署的前提条件**） | 反向代理 + 路径前缀拆分；管理端点另有 Bearer |
| **SQL 方言仓 / 国内对象存储「已验证」的宣称** | 不宣称 | 没有真实实例就不能写「已验证」；本轮只给构建 + 单测证据 | 用户自测后按实际介质反馈升级 |

---

## 7. 本次会话实际改动（与发布相关）

| 仓 | 改动 | 性质 |
|---|---|---|
| `go-sqlite3-storage` | DSN 默认并发参数（含 modernc busy_timeout）+ `dsn_params_test.go`；忽略测试产生的 WAL/SHM | 修复（发布级） |
| `storage-lock-cloud-api` | Python 客户端 `_chmod_own_only`；`--data empty` 按文档落到内存存储（含 `TestOpenStorageEmptyMeansMemory`）；`.gitignore` 忽略 `__pycache__` | 修复（发布级） |
| `go-storage-lock-test` | 租期基线可伸缩（`STORAGE_LOCK_TEST_LEASE`）、各用例与 integration factory 对齐基线；fake-s3 默认只绑 `127.0.0.1` | 测试基建 |
| `go-storage-lock` | 本文与 RELEASE_PLAN 实测记录 | 文档 |
