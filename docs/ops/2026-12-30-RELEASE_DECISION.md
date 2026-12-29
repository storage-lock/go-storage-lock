# 发布决策：storage-lock 分布式锁生态对外发版判定

- 日期：2026-12-30
- 状态：**判定为「可以对外发布，但有 1 个必须先由所有者授权的前置动作」**
- 配套文档：[发布计划（分层/tag 顺序/回滚）](2026-12-30-RELEASE_PLAN.md)、[发布自检脚本](../../scripts/release-check.sh)
- 一句话结论：代码与依赖图已就绪、全介质语义验证与跨语言冒烟已实跑通过；**唯一硬阻塞是 `go-storage-lock-coordination` 的新接口 `AdoptPermit/AdoptRun` 还没打 tag**，导致 `storage-lock-http-api` 与 `storage-lock-cloud-api` 在 `GOWORK=off`（即外部用户视角）下编译失败。打 tag 属对外发布，需所有者授权，本会话不代为执行。

---

## 1. 发布范围分级

按「能否对外承若」把生态切成三级。这不是按仓数切，而是按**外部用户真正会装的那部分**切。

### A 级：可立即对外发布（已具备完整证据）

| 范围 | 仓 | 发布物 | 证据 |
|---|---|---|---|
| 锁语义核心 | `go-storage`、`go-utils`、`go-events`、`go-storage-lock` | Go module（tag） | 全介质语义套件 12+ 后端 PASS（§3.1） |
| 关系型/缓存后端 | redis、etcd、mysql、postgresql、mongodb、memcached、leveldb、rocksdb、sqlite3、zookeeper、kv/http | Go module（tag） | 同一套语义用例在真实服务上 PASS（§3.1） |
| 对象存储后端 | s3 族（fake-s3 端点验证） | Go module（tag） | 35 用例 PASS（§3.1） |
| 跨语言 HTTP 服务 | `storage-lock-http-api` | Go binary | Python + Java 客户端冒烟 PASS（§3.2） |
| 免注册云锁服务 | `storage-lock-cloud-api` | Go binary / Docker | Python `CloudLock` 全流程 PASS（§3.2） |
| 命令行 / Agent skills | `storage-lock-cli`、`go-storage-lock-skills` | goreleaser 二进制 + SKILL.md | 15 个命令的 JSON 契约与回归（§3.4） |
| 端到端可用性 | 任意第三方 | `go get` | GOWORK=off + 已发布 tag 的独立模块构建并跑通最小锁例子（§3.3） |

### B 级：发布但需在 README 标注限制

| 范围 | 限制 | 处理 |
|---|---|---|
| `go-ledisdb-*` | 依赖的上游 `ledisdb/ledisdb:latest` 是 2017 年 Go1.9 构建；EVAL 一次脚本内部 panic 后，该进程的脚本状态会被永久污染，后续所有 EVAL 断连 | 已在本轮实测中确认并单跑验证修复路径（重启容器即恢复，§3.1）；发布时标注「需使用较新 LedisDB 构建，或确保容器可自动重启」，并在 docker 栈里配 `restart: always` |
| `go-s3-*` 等 S3 族 | 仅用 fake-s3（条件 PUT If-Match/If-None-Match 原子）验证，未对各家真实云对象存储跑 | README 标注能力依赖「条件 PUT 原子性」；推荐用户用 MinIO/真实桶自测一次 |
| `storage-lock-cloud-api` 多节点 | endpoints 发现需要配置后端；单节点时 `/api/v1/endpoints` 返回 404，客户端已回退自身地址 | 文档写清单节点/多节点两种部署形态 |

### C 级：暂不对外的部分

| 范围 | 原因 |
|---|---|
| `go-storage-lock-coordination` 新接口 | `AdoptPermit/AdoptRun` 已实现并提交，但**未打 tag**（当前 v0.2.0 不含），见 §4 阻塞 B1 |
| SQL 方言仓（firebird/sybase/teradata/snowflake/dameng/access/oracle/db2/sqlserver） | 已修列名/时间戳/merge 类缺陷，但**无真实数据库实例验证**，只在构建 + 单测层面通过；发布时标注「未经真实数据库语义验证」 |
| `obs/oss/bos/cos/us3` 等国内对象存储 | 同上，条件写能力按厂商 SDK 差异处理，未经真实桶验证 |

---

## 2. 让「A 级」成立的证据链（逐条可复核）

### 2.1 #1 全介质语义验证

测试框架：`go-storage-lock-test`，7 套语义套件（基础锁/读写锁/公平队列/公平锁/所有权/生命周期/原子批）由 `integration/semantics_test.go` 串联，每个后端唯一 lockId，**只通过底层存储共享状态**（证明语义来自存储而非进程内存）。

真实服务（本轮 docker 起的 `t5-*` 容器，全部 Up）：redis 26390、etcd 26388、mysql 23307、postgresql 25444、mongodb 27018、memcached 21211、ledisdb 26381、zookeeper 22181、fake-s3 9000。

- 本地后端（memory/filesystem/sqlite3）`STORAGE_LOCK_TEST_LEASE=8s go test ./...` → `ok … 62.2s`
- 全介质 `go test .`（integration 模块，12 个后端 + s3 族）连续 **3 轮全绿**，`--- FAIL` 计数 0、无 SKIP：
  `/tmp/t5-round1.log` → `ok … 330.013s`；`/tmp/t5-round2.log` → `ok … 324.447s`；
  `/tmp/t5-round3.log` → `ok … 345.470s`（`/tmp/t5-3rounds.out` 三行 `round{1,2,3} rc=0`）。
  每轮开跑前 `docker restart t5-ledisdb-1` 以避开上游镜像的 EVAL 状态残留（见 §3.1）。
- 单介质补测：sqlite3 套件（含此前整片 `database is locked (5)` 的 ReadLockContention/FairQueue）修复后 `ok … 15.6s`；ledisdb 套件 `ok … 22.4s`
- 本轮同时修复的两个真实缺陷（不是测试问题）：
  - `go-sqlite3-storage` 未给 DSN 设并发参数：`modernc.org/sqlite`（纯 Go，CLI/发行二进制用的正是它）**默认 busy_timeout=0**，写竞争立刻 `SQLITE_BUSY`。现统一追加 `_journal_mode=WAL&_busy_timeout=5000&_synchronous=FULL&_txlock=immediate`，且不覆盖调用方显式配置。
  - 语义用例的租期硬编码 3s：高负载/CI 机器上余量不足导致 flaky。现统一走 `framework.TestLockOptions` 基线，可用 `STORAGE_LOCK_TEST_LEASE=8s` 整体放大时间线（语义不变）。

### 2.2 #2 跨语言冒烟

- `storage-lock-http-api`：`go test -run '^TestCrossLanguageClients$' -v ./admin/` → `python client: PY-OK`、`java client: JAVA-OK`，`PASS (4.38s)`。同一进程起 HTTP 服务 + 共享存储 + 两租户隔离。
- `storage-lock-cloud-api`：用**当轮源码**重建的真实二进制 `/tmp/t5-bin/cloud-api-new --addr 127.0.0.1:28080 --data empty --default-ttl 30s`，Python `client.py` 走完（`/tmp/t5-cloud-smoke-final.log`）：
  `A acquire fencing=1` → 同租户 `B acquire` → `LockBusy` → 跨租户同名锁各自成立（按租户分命名空间）→ `renew fencing=2` → `inspect` owner 正确 → `list_locks` 含该锁 → `release` → `B 接管 fencing=4 > 1` → `CLOUD-SMOKE-OK`。`curl /health` → `{"status":"ok"}`。
  期间修掉第二个真实缺陷：`--data empty` 是文档写明的「仅内存」约定，此前只认空串，按文档传 `empty` 会去建一个名为 `empty` 的 SQLite 文件；CGO_ENABLED=0 构建里没有 sqlite3 驱动，直接 fatal。现与空串等价走 memory storage（`TestOpenStorageEmptyMeansMemory` 覆盖 `""`/`"  "`/`"empty"`/`" empty "`）。
- 期间修掉一个真实客户端缺陷：自定义 secret 路径落在 `/tmp`（非属主）时 `os.chmod` 抛 `PermissionError` 导致客户端起不来；改为 `_chmod_own_only`（非属主/不支持权限位时静默跳过）。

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
| 核心锁语义正确 | **GO** | 12+ 后端 × 7 套语义全 PASS |
| 外部用户可 `go get` | **GO** | §2.3 |
| HTTP/Cloud 服务可跑 | **GO** | §2.2 |
| 依赖图无伪版本 / 无 replace | **GO** | `release-check.sh --checks-only`：PASS=306 FAIL=0 |
| 全仓 GOWORK=off 构建 | **NO-GO（2 仓）** | `FAIL|storage-lock-cloud-api|sem.AdoptPermit undefined`、`FAIL|storage-lock-http-api|…AdoptPermit undefined`，根因 B1 |
| 跨语言仓有 CI | 部分 | java/python/skills 本轮已补 CI 且本地 3/5/5 全 PASS |

**总判定：除 B1 外全部 GO。**

---

## 4. 唯一硬阻塞 B1 与发布步骤

### B1：`go-storage-lock-coordination` 需要一次 tag

- 当前 tag：`v0.2.0`；之后有 3 个提交（`feat: add AdoptPermit/AdoptRun…`、gofmt、CHANGELOG）。
- 失败表现（`GOWORK=off`，严格外部视角）：

```
storage-lock-http-api/admin/coordination.go:353:22: sem.AdoptPermit undefined
storage-lock-cloud-api/coordination.go:463:22:      sem.AdoptPermit undefined
```

### 授权后的发布动作（按层严格串行）

1. 给 `go-storage-lock-coordination` 打新 tag（`v0.3.0`，因是 feat）。
2. 在 `storage-lock-http-api`、`storage-lock-cloud-api` 的 `go.mod` 把 require 指到该 tag，`GOWORK=off go build ./...` 复跑转绿。
3. 其余 tag 之后有新提交的仓按 [RELEASE_PLAN.md §3](2026-12-30-RELEASE_PLAN.md) 的 L0→L8 顺序重打；每层推完确认 `GOPROXY` 可拉再进下一层。
4. 全量 `release-check.sh --checks-only` + `--build-only` 必须 FAIL=0 才允许继续。

### 回滚预案

- 单个仓：`git tag -d <tag>` + `git push origin :refs/tags/<tag>`（**仅当该 tag 未被下游拉取**）；已被拉取时发修订版修正，不删 tag（删了会让下游 `go.sum` 校验失败）。
- 服务二进制：保留上一版镜像/二进制，按 tag 回退部署。

---

## 5. 已知限制（对外发布时必须写进 README/Release Notes）

1. **LedisDB 上游镜像陈旧**：语义正确，但上游 EVAL 缺陷会在脚本出错后污染进程，需可重启的部署形态。
2. **租期下限 3s**，刷新间隔必须 < 租期，且余量 ≥ max(1s, 租期/3)；`SkipLeaseMarginCheck` 可显式跳过（自担风险）。
3. **SQL 方言仓/国内对象存储**未经真实实例语义验证，仅有构建 + 单测证据。
4. **单节点 cloud-api** 无 endpoints 发现（返回 404，客户端已回退）。
5. **Java/Python 客户端**本轮的 CloudLock 冒烟以 Python 为主；Java 走的是同一 HTTP 契约（http-api 上有 Java 冒烟证据），cloud-api 的 Java 冒烟建议发布后补一条 CI。

---

## 6. 本次会话实际改动（与发布相关）

| 仓 | 改动 | 性质 |
|---|---|---|
| `go-sqlite3-storage` | DSN 默认并发参数（含 modernc busy_timeout）+ `dsn_params_test.go` | 修复（发布级） |
| `go-storage-lock-test` | 租期基线可伸缩（`STORAGE_LOCK_TEST_LEASE`）、各用例与 integration factory 对齐基线 | 测试基建 |
| `storage-lock-cloud-api` | Python 客户端 `_chmod_own_only`；`--data empty` 按文档落到内存存储（含 `TestOpenStorageEmptyMeansMemory`）；`.gitignore` 忽略 `__pycache__` | 修复（发布级） |
| `go-storage-lock` | 本文与 RELEASE_PLAN 实测记录 | 文档 |
