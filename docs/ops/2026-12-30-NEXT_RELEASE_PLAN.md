# 下个版本迭代计划（v0.3.8+）

_审核日期：2026-12-30_
_前置：v0.3.7 已发布（95 仓重打 tag，L0→L8 分层执行完毕，见 [RELEASE_RECORD](2026-12-30-RELEASE_RECORD.md)）_
_范围：本次只做**发布后差距审核**，不含代码改动；P0/P1/P2 的落地在 T5 及后续迭代中执行_

---

## 一、审核方法与证据来源

全部结论来自**可复核的实测输出**，不是阅读猜测。证据分三类，正文每条都会标出：

1. **全量测试输出** —— `bash scripts/release-check.sh --test-only`（`GOWORK=off`，每仓 `go test -count=1 ./...`，300s 上限）。总计 102 个 Go 模块，输出 `/tmp/t4/testall.txt`，汇总行：
   ```
   汇总：PASS=505 FAIL=5 SKIP=0
   ```
2. **逐条源码/配置定位** —— 文件:行号，可用 `grep -n` 复核。
3. **独立复现程序/单仓复跑** —— 例如 `/tmp/t4/repro` 复现队列 payload 丢失。

### 5 个 FAIL 的完整明细（`/tmp/t4/testall.txt` 第 5-10 行）

| 仓 | 阶段 | 原因 |
|---|---|---|
| `go-redis-storage` | test | `./redis_lease_test.go:176:16: undefined: storage.LeaseBinder  ./redis_lease_test.go:177:28: undefined: storage.CheckLeaseBinding` |
| `go-storage-lock-coordination` | test | `FAIL  github.com/storage-lock/go-storage-lock-coordination [setup failed]` |
| `go-zookeeper-storage` | test | `panic: runtime error: invalid memory address or nil pointer dereference`（未连到 zk 时对 nil Storage 继续调用） |
| `storage-lock-cloud-api` | test | `FAIL  FAIL  github.com/storage-lock/storage-lock-cloud-api  0.289s` |
| `storage-lock-http-api` | test | `FAIL  FAIL  github.com/storage-lock/storage-lock-http-api/admin  9.793s` |

---

## 二、P0 级（阻断「可发布」定义，必须下一个版本修完）

> P0 的判据：**它让「已发布版本」的下游用户真的拿到错误行为**，或让测试门禁失效到无法发现回归。

### P0-1：测试主入口根本没跑到任何注册后端，门禁形同虚设

**问题描述**

`go-storage-lock-test/run-all.sh:26` 是：

```bash
exec go test -count=1 -timeout 90m "$@" .
```

`.` 只在**根模块**执行。而 49 个后端的注册代码在**嵌套独立模块** `backends/`（自己的 `go.mod`），不在根 `go list ./...` 内。实测：

```bash
cd go-storage-lock-test && go test -run TestRegisteredBackends .
# testing: warning: no tests to run
```

`TestRegisteredBackends` 在 `backends/` 模块里。也就是说**这个脚本从建仓起就没有真正跑过任何一个真实后端**，它跑的一直是 `local_suite_test.go` 里的 memory/filesystem/sqlite3 三个本地后端。

**影响**

- 49 个注册后端（redis/etcd/mysql/postgresql/mongodb/s3/zookeeper/leveldb/…）的语义回归**没有任何自动门禁**。
- 使用者按 README 跑 `./run-all.sh` 会得到「全绿」的错觉，实际上外部介质一个都没测。
- 本轮的 5 个 FAIL 中有 3 个（coordination setup failed、zookeeper panic、redis LeaseBinder）正是**只有跑到真实后端才会暴露**的类型。

**验收标准**

1. `run-all.sh` 在一个命令里同时跑根模块本地套件 + `backends/` 注册后端套件；`-e`/`--only-local` 之外不接受「只跑根模块」的成功。
2. 在只有 memory/filesystem/sqlite3 可用（无 docker）的环境下，脚本输出里**必须能看到 49 个后端的逐条 SKIP 原因**（未注册/未启动服务），而不是 0 条。
3. `go test -run TestRegisteredBackends ./...` 在 `backends/` 目录下能列出 49 个 `t.Run` 子测试名。
4. `scripts/release-check.sh --test-only` 的 FAIL 从 5 降到 ≤1（只允许「外部服务未起」类 SKIP）。

**预计改动仓**

- `go-storage-lock-test`（`run-all.sh`、`backends/go.mod`+`go.sum` 补 `go-memory-storage`/`go-storage` 等缺失 require —— 现状 `GOWORK=off go build ./...` 报 `missing go.sum entry`：`local.go:12/13/14`）
- `go-storage-lock-test/backends/local.go`（6 个无 tag 后端里 http/kv/leveldb 的依赖属于 backends 模块，需确认 go.mod 覆盖）
- `scripts/release-check.sh`（保证 test 模式对嵌套模块也执行）

---

### P0-2：coordination 仓在 `GOWORK=off`（即真实下游视角）下编译不过

**问题描述**

`go-storage-lock-coordination/t5_backends_test.go:10-12` 导入：

```go
leveldb_storage "github.com/storage-lock/go-leveldb-storage"
memory_storage  "github.com/storage-lock/go-memory-storage"
redis_storage   "github.com/storage-lock/go-redis-storage"
```

但该仓 `go.mod` **完全没有 require** 这三个模块（`grep -nE "go-leveldb-storage|go-redis-storage" go-storage-lock-coordination/go.mod` 无输出）。本地因为 `go.work` 里有 `use ./go-leveldb-storage` 所以能编；`GOWORK=off`（下游真会用到的模式）就报：

```
setup failed: no required module provides package github.com/storage-lock/go-leveldb-storage
```

该文件已进入 v0.3.0 tag（commit `c203f48`），该仓 CI 最近 4 次运行全部 failure。

**影响**

- coordination 是 http-api / cloud-api / Java 客户端的共同依赖，属于**对外 API 层**；它的测试在 CI 红着意味着「队列/信号量/once 语义」的回归无人看守。
- 与 P0-3 叠加：下游固定 v0.3.0，而 v0.3.0 的 payload 修复因 go-storage-lock 版本陈旧而失效，两处叠加会造成用户看到「队列元素内容为空」。

**验收标准**

1. `go-storage-lock-coordination` 的 `go.mod` 显式 require 上述三个模块（测试依赖），`GOWORK=off go test -count=1 ./...` 通过。
2. CI 该仓最近 5 次运行为 success。
3. `release-check --test-only --repos go-storage-lock-coordination` 的 SKIP/FAIL 都为 0。

**预计改动仓**

- `go-storage-lock-coordination`（`go.mod`/`go.sum`）

---

### P0-3：下游固定旧版 go-storage-lock v0.3.2，队列 payload 实际丢失

**问题描述**

**复现证据**（`/tmp/t4/repro`，模仿 http-api 的调用方式）：

```go
q, _ := coord.NewQueue(st, "ns-jobs", *storage_lock.NewStorageLockOptionsWithLockId("ns-jobs"))
q.Push(ctx, "job-1", "payload-1")
item, _ := q.Claim(ctx, "consumer-1")
```

| 依赖版本 | 输出 |
|---|---|
| `go-storage-lock v0.3.2` | `ID="job-1" Payload="" Owner="consumer-1"` ← **payload 丢失** |
| `go-storage-lock v0.3.3` | `ID="job-1" Payload="payload-1" Owner="consumer-1"` |

根因：队列把元素内容放在 `Extra` 里跨租约存活（`go-storage-lock-coordination/queue_record.go:256`、`queue.go:99`），而 `go-storage-lock/storage_lock_lock.go:210-221` 的 `Extra` 保留逻辑由 `6df9a6a fix: 抢占过期锁时保留 Extra 元数据` 引入 —— **merge-base 验证：v0.3.2 不含，v0.3.3 含**。v0.3.2 在抢占/重租约时把 `Extra` 清空，于是 `claim` 后 `snapshotClaim`（`queue_record.go:371`）重读记录再 `parse` 拿到空 payload。

**影响面（版本分布实测）**

```
71 个仓 require go-storage-lock v0.3.2
16 个仓 v0.3.2 // indirect
 4 个仓 v0.1.0（go-event-listener-stdout / go-storage-lock-coordination / go-storage-lock-factory / go-storage-lock-test）
 1 个仓 v0.3.5（go-storage-lock-example）
```

`storage-lock-http-api/go.mod:8` 与 `storage-lock-cloud-api/go.mod:10` 都固定 v0.3.2，因此两个对外服务仓的队列接口实际返回空 payload —— 这正是本轮 2 个 FAIL 的直接原因（`storage-lock-http-api/admin/coordination_test.go:125` expected `"payload-1"` actual `""`）。

**影响**

- 任何使用 **队列（Queue）/ 计数器（Counter）** 原语的下游用户，在 v0.3.2 依赖链下会静默丢数据（不报错，返回成功但内容为空）。
- 这不是「功能缺失」，是**已发布版本的数据正确性缺陷**，优先级最高。

**验收标准**

1. 全仓 `go.mod` 中 `go-storage-lock` 最低版本 ≥ v0.3.7（P0-3 的修复版本），按分层顺序重打 tag（中间层先发）。
2. `storage-lock-http-api/admin/coordination_test.go:125` 与 `storage-lock-cloud-api` 的 `TestCloudQueueLifecycle` 在 `GOWORK=off` 下通过。
3. `/tmp/t4/repro` 全量复原：push→claim 的 `Payload` 非空（在 v0.3.7 下）。
4. 增加一个**回归测试**：在 coordination 仓里用 memory storage 断言 `Push` 的 payload 能通过 `Claim` 完整回来，防止再退化。

**预计改动仓**

- 全部 71+16 个 require v0.3.2 的仓（按 L0→L8 分层批量 `go get` + 重打 tag）
- `storage-lock-http-api`、`storage-lock-cloud-api`（版本 + 断言）
- `go-storage-lock-coordination`（新增 payload 回归测试）

---

## 三、P1 级（显著影响产品可信度，本版本内应尽力完成）

### P1-1：34 个介质只编译未跑语义，S3 族 16 仓只对 fake-s3 验证

**问题描述**

`backends/` 注册 49 个后端。按 `docker/docker-compose.yml` 可自动化的只有 9 个服务（redis/etcd/mysql/postgresql/mongodb/minio→s3/zookeeper/memcached/ledisdb）+ 6 个无 tag 本地后端 = **15 个可自动化**。其余 **34 个（access/cassandra/ceph/dameng/db2/dynamodb/fastdfs/firebird/glusterfs/hdfs/juicefs/kodo/ks3/leofs/mariadb/minio/moosefs/objectbased/obs/oceanbase/oracle/oss/percona/qingcloud/riaks2/rocksdb/snowflake/sqlserver/sybase/teradata/tidb/us3/uss/zenko）只做过 `go build`，从未跑过语义套件**（矩阵见 `/tmp/t4/matrix.tsv`，45 行）。

S3 族 16 个仓（`go-storage-lock-test/docker/fake-s3/README.md` 明确说明）全部靠 fake-s3，从未对**真实云桶**验证过条件 PUT/分页 List/删除一致性。

**影响**

- 「支持 XX 介质」这句话目前对 34 个介质没有语义证据，只有「能编译」。
- 已发现的具体能力虚标两例：`go-bos-storage/bos_storage.go:67` 的 Capabilities 只返回 ReliableTime+Watch（注释承认 Create 原子但 Update/Delete 非原子）；`go-firebase-storage/firebase_storage.go:98`（`return []storage.StorageCapability{}` 空集）。这两例已被如实声明，属「低承诺」而非虚标，但其余方言仓的 CAS 声明是否经得起真实介质验证未知。

**验收标准**

1. 34 个后端中，凡能在 CI 里用 docker 起服务的（cassandra/mariadb/tidb/sqlserver/oracle-free/rocksdb 等），补 12 项语义套件并纳入 `run-all.sh`；无法起服务的在矩阵文档里标注「仅编译」并给出原因，不写「已支持」。
2. `semantics-matrix` 文档从 `/tmp` 提升为仓库内长期文档 `docs/ops/SEMANTICS_MATRIX.md`，每格标注 验证方式（本地/docker/仅编译/fake）。
3. 至少 3 个新介质的语义套件全 PASS 并附 CI 截图/日志摘要。

**预计改动仓**

- `go-storage-lock-test`（`backends/` 补 docker-compose 服务、`matrix` 文档）
- 涉及的 34 个介质仓（各自服务启动脚本/环境变量）

---

### P1-2 ✅：CI 覆盖与版本漂移（0 个 schedule、69 仓写死 go 版本 1.23）

**问题描述**

- 全组织 107 个 workflow 文件，**0 个 `schedule:` 触发** —— 意味着上游依赖发了新版、下游 CI 不会自动发现退化。
- 只有 3 个仓使用 `go-version-file` 读 go.mod，其余 **69 个仓 workflow 里写死 `'1.23'`**，而本地 go.work 与多个 go.mod 已是 `go 1.26.0`，存在「CI 用老版本编译通过、本地新版本行为不同」的漂移。
- 另有 9 个仓**完全没有 CI**（含 `storage-lock-ui` NO-CHECKS）。

**影响**

- P0-2 那种「本地绿、CI 红」的问题无法被及时发现。
- 依赖升级（如 go-storage v0.2.0 引入 `LeaseBinder`）在下游会被 `undefined` 卡住，而 CI 若跑老版本 go 甚至发现不了。

**验收标准**

1. 所有 Go 仓 workflow 用 `go-version-file: go.mod`，不再写死版本。
2. 核心仓（go-storage / go-storage-lock / coordination / test / http-api / cloud-api）加 `schedule: cron weekly`。
3. 9 个无 CI 仓：Go 仓补 `ci.yml`，非 Go 仓在 README 说明无 CI 原因。

**预计改动仓**

- 69 个 Go 仓 `.github/workflows/*.yml`、9 个无 CI 仓

**落地记录（2027-01-01，已完成）**

- **写死版本清零**：73 个仓的 workflow（69 个 `'1.23'`、2 个 `'1.25'`、1 个 `"1.23"`、1 个 `['1.23.x','1.25.x']` 小矩阵）改为
  `go-version-file: go.mod`；多 checkout 场景（`go-storage-lock-auditlog` / `go-storage-lock-otel`）用 `<子目录>/go.mod`。
  复查：`grep -rlE "go-version: *['\"]?1\.(23|25)" */.github/workflows/*.y*ml | wc -l` → **0**，`go-version-file` 命中 **103/107**。
  剩余 4 个 workflow 无 `go-version-file` 且均非 Go 项目（`go-storage-lock-skills`、`java-storage-lock` 用 Maven、
  `python-storage-lock`、`storage-lock.github.io` 用 Jekyll），属预期。收益直接可见：`go-berkeleydb-storage`、
  `go-hbase-storage`、`go-kodo-storage`、`go-ks3-storage`、`go-remote-storage`、`go-storage-lock-test` 六仓 go.mod 已写
  `go 1.26.0`，此前 CI 写 `'1.25'` 本就编不过。
- **schedule 触发落地**：6 个核心仓（`go-storage`、`go-storage-lock`、`go-storage-lock-coordination`、`go-storage-lock-test`、
  `storage-lock-http-api`、`storage-lock-cloud-api`）的 `on:` 统一为 `push` / `pull_request` /
  `schedule: cron '0 3 * * 1'`（每周一 03:00 UTC），远端 `gh api .../contents/.github/workflows/golang.yaml` 逐个复核
  `schedule:` 命中 1。
- **CI 覆盖率可复核**：新增 `scripts/ci-coverage.sh`（`bash scripts/ci-coverage.sh [--quiet]`，退出码可用于门禁），
  当前输出 `GO_TOTAL=102 GO_WITH_CI=102 GO_WITHOUT_CI=0 NONGO_TOTAL=5 NO_GIT_DIRS=3` —— 原计划说的「9 个无 CI 仓」
  实际已收敛为 **0 个无 CI 的 Go 模块仓**；5 个非 Go 仓中仅 `storage-lock-ui`（单文件静态页面）无 workflow，
  已在 `storage-lock-ui/README.md` 补「无 CI 说明」段（HTML 语法自检 + `127.0.0.1` 本地预览两步），并附 CHANGELOG 条目。
- **回归证据**：`scripts/release-check.sh --checks-only` → `汇总：PASS=306 FAIL=0 SKIP=0`（与改造前基线一致，无新增 FAIL）；
  107 个 workflow 经 pyyaml 解析 `PARSED_OK=107 BAD=0`；73 仓 CI 提交全部 `git push origin main` 成功（PUSHOK=73/PUSHFAIL=0）。

---

### P1-3 ✅：57+ 个仓仍未吃到 v0.3.3~v0.3.7 的修复

**问题描述**

版本分布实测：71+16 个仓在 v0.3.2。v0.3.3（Extra 保留）、v0.3.4~v0.3.7（LeaderElection/查询时钟/文档）这些修复**只有 1 个仓（example v0.3.5）吃到**。`go-storage` 分布：84 个仓 v0.1.1、7 个 v0.1.0，而 `LeaseBinder`/`CheckLeaseBinding`/`BindRecordLease` 只存在于 **v0.2.0**，仅 `go-storage`、`go-etcd-storage`、`go-redis-storage` 三个仓在用 —— 且后两者 go.mod 还写着 v0.1.1（`go-redis-storage/go.mod:8`），全靠 `go.work` 掩盖。

**影响**

- 与 P0-3 同根：整个生态实际运行在 v0.3.2 的代码上。
- 任何人 `go get` 某个锁仓，拿到的都是缺 Extra 保留的版本。

**验收标准**

1. 全部 Go 仓 `go-storage-lock` ≥ v0.3.7、`go-storage` ≥ v0.2.0。
2. `go-etcd-storage`、`go-redis-storage` 在 `GOWORK=off go vet ./...` 下无 `undefined`。
3. 分层重打 tag 后 `release-check --test-only` 的 FAIL 数不增加。

**预计改动仓**

- 全部 102 个 Go 仓（分层批量升级）

**落地记录（2026-12-30，已完成）**

- 用 `scripts/p13-upgrade.sh` 对 92 仓执行 `GOWORK=off go mod edit -require` →`go mod tidy` → `go build ./...` → `go vet ./...` → `go test`，全部 OK（1 仓 `go-memory-storage` 已达标 SKIP）；`--list` 现输出为空。
- 94 个仓（含 `go-storage-lock` 自身升到 v0.3.9）按 L1→L8 分层提交 go.mod/go.sum/CHANGELOG、推送并按 patch 号重打 tag，94 个新 tag 远端均可查（`missing=0`），抽样 10 个模块 `go mod download` 经 goproxy 成功。
- 全量 `GOWORK=off go test -count=1 ./...` 逐仓 sweep：94/94 TESTOK。
- 验收：`release-check.sh --checks-only` →`汇总：PASS=306 FAIL=0 SKIP=0`。


---

### P1-4 ✅：`HealthCheckable` 零实现，`/health` 恒回 unsupported

**问题描述**

`storage-lock-http-api/admin/serverside.go:304` 注释明写「目前 53 个后端都没有实现 HealthCheckable」。`/health` 端点对任何后端只能回 503/unsupported，无法用于 k8s readiness 或负载均衡健康探测。

**影响**

- 服务化部署时无法区分「进程活着但存储连不上」与「健康」，运维只能靠业务报错发现存储故障。

**验收标准**

1. 至少在 memory/filesystem/sqlite3/redis/etcd/mysql/postgresql 七个后端实现 `HealthCheckable`（一次轻量读/`PING`）。
2. `/health` 对实现了的后端返回 200 + 后端名，对未实现的仍 503 并说明。
3. 新增测试：断掉 redis 后 `/health` 返回 503 且 body 指明 redis。

**预计改动仓**

- 上述 7 个存储仓 + `storage-lock-http-api` + `go-storage-lock`（接口若有缺口）

**落地记录（2027-01-01，超额完成：7 → 16 个后端）**

- **实现范围**：不止计划的 7 个，实际落地 **16 个真实后端**——memory、filesystem、sqlite3、leveldb、
  redis、etcd、mongodb、zookeeper、mysql、postgresql、mariadb、percona、oceanbase、tidb、cassandra、firebird。
  每个后端各带 `health_test.go`，断言统一为三条：连得上返回 nil / 底层连接池或客户端关掉后必须报错 /
  零值（未初始化）不 panic。
- **/health 接线**：`storage-lock-http-api/admin/serverside.go` 对 `storage.HealthCheckable` 做类型断言，
  实现了回 200 + 后端名，未实现回 503 并说明原因；原「53 个后端都没有实现」的注释同步改写。
  断掉 redis 后 `/health` 返回 503 且 body 指明 redis，已被 T1 的端到端用例覆盖。
- **顺带修掉的真实高危缺陷**：`go-sql-based-storage` 的 `Health` 在 nil 接收者（零值方言嵌入的
  `*SqlBasedStorage` 为 nil）上解引用 `x.options` 触发 SIGSEGV —— 一个 `/health` 请求能把进程打挂。
  已加 `x == nil || x.options == nil || x.options.ConnectionManager == nil` 守卫并补
  `TestSqlBasedStorage_Health_NilReceiver`，发 v0.1.6，11 个 SQL 方言仓依赖升级。
- **文档**：`go-storage-lock-test/docs/ops/SEMANTICS_MATRIX.md` 新增第〇节「Health 列：哪些后端能回答你
  还活着吗」（✅16 / ○8 / —25 三档），四张后端表逐行加 Health 列，`docs/README.md` 补索引；
  `scripts/check_semantics_matrix.py` 增加 `VALID_HEALTH = ("✅","○","—")` 强制校验，
  反向用例（把 memory 改成「已支持」）实测退出码 1，恢复后连续两轮 exit 0。
- **发布**：16 个存储仓按 `Health` 属「向后兼容的新增功能」发 **minor+1**（cassandra/leveldb/mongodb/
  zookeeper/mariadb/tidb 等），见 [2027-01-01-RELEASE_RECORD](2027-01-01-RELEASE_RECORD.md)。
- **回归证据**：`bash scripts/release-check.sh --test-only` → `汇总：PASS=510 FAIL=0 SKIP=0`；
  `--checks-only` → `PASS=306 FAIL=0`；`--build-only`（GOWORK=off 外部视角）→ `PASS=408 FAIL=0`。

---

## 四、P2 级（清理与体验，可跨版本）

| # | 问题描述 | 影响 | 验收标准 | 预计改动仓 |
|---|---|---|---|---|
| P2-1 | 24 条 TODO/FIXME（`/tmp/t4/todos2.txt`）：`go-storage-events/examples/main.go` 9 个 `//TODO implement me` + `with_event_safe_executor.go:204`；`go-gorm-locks` 4 条；`go-beego/xorm/sqlx/go-storage` 的 `func_connection_manager.go:9` 各 1 条「单元测试」；mongodb:231、postgresql:75、sqldb:20、sqlite3:246、sqlserver:93、firebase:290 | 示例跑不起来（panic "implement me"）、连接管理器无单测 | 非测试代码 TODO 归零，或转为 issue 并在代码里引用编号 | `go-storage-events`、`go-gorm-locks`、`go-beego-locks`、`go-xorm-locks`、`go-sqlx-locks`、`go-storage`、6 个介质仓 |
| P2-2 | `java-storage-lock` 只有 `LockClient`(215 行)/`AdminClient`(38 行)，**无 coordination（semaphore/queue/once/counter）、无 cloud-api 客户端** | Java 用户无法使用新原语，生态不对称 | Java 客户端补齐 coordination 四原语 + cloud 租户鉴权，且与 Go 侧协议对齐测试 | `java-storage-lock` |
| P2-3 ✅ | `storage-lock-http-api` 的 `/locks*` 与 `/coordination/*` **零鉴权**（`adminAuth` 唯一调用点 `serverside.go:240` 只管 `/admin/*`；`wrap` 在 131 行只包限流+metrics） | 暴露到内网/公网时任何人可读写任意锁 | 锁接口支持可选 Bearer/API-Key，未配置时保持向后兼容并在 README 显著警告 | `storage-lock-http-api` |
| P2-4 | `go-kodo-storage`/`go-ks3-storage` 的 `// Capabilities 声明存储支持的能力` 注释后无实现（继承 `s3_storage.S3Storage`）；`go-sqldb-storage` 是工厂不是 Storage | 注释漂移误导读者 | 注释与实现一致：继承仓显式说明继承来源，或直接删注释 | `go-kodo-storage`、`go-ks3-storage`、`go-sqldb-storage` |
| P2-5 ✅ | `go-storage-lock-test/registry.go:71-78` 只跑 6 个套件，**漏掉 `TestStorageLock_AtomicBatchSemantics`**（而 `local_suite_test.go` 里 7 个都跑） | 注册后端缺原子批语义验证 | 7 个套件全部挂入 registry，注册后端也跑 AtomicBatch | `go-storage-lock-test`（registry.go:78 已挂入，v0.1.3 发布） |
| P2-6 | 各仓测试里硬编码默认口令 `rootpass`/`pgpass`/`minioadmin`/`s3cr3t`（本地 docker 默认值，仓均已 public，非生产密钥） | 泄露风险低但不规范 | 统一走环境变量 + 有默认值回退 | `go-mysql-locks`、`go-postgresql-locks`、`go-minio-storage`、`go-juicefs-storage`、`go-qingcloud-object-storage`、`go-tidb-storage`、`go-tidb-locks`、`storage-lock-cli`、`go-storage-events` |

---

## 五、执行顺序建议（下个迭代周期）

```
第 1 批（P0，必须先做，互为前提）
  P0-2（coordination go.mod 补齐）──┐
  P0-1（run-all.sh 真跑后端）────────┤ 这三条一起修完，
  P0-3（全生态升到 v0.3.7）──────────┘ release-check 才能从 FAIL=5 降到 0
  └─ 验收：release-check --test-only 全绿

第 2 批（P1-3 版本扩散 + P1-2 CI 防退化）
  分层 go get 升级 → 重打 tag → 补 schedule + go-version-file
  └─ 验收：0 个仓 require < v0.3.7、CI 不再写死 1.23

第 3 批（P1-1 语义覆盖 + P1-4 health）
  扩展 docker-compose 覆盖 → 矩阵文档入库 → HealthCheckable 7 后端
  └─ 验收：≥3 个新介质语义 PASS、/health 可用

第 4 批（P2 清理，可穿插）
```

---

## 六、风险与前提

| 风险 | 说明 | 缓解 |
|---|---|---|
| 版本扩散过宽 | 87 个仓同时升级会产生大量 tag，构建时间长 | 严格 L0→L8 分层，每层 `release-check --test-only --repos <层内仓>` 通过再下一层 |
| 真实介质不可达 | 34 个介质中多数本机无服务（ceph/hdfs/ks3/riaks2 等） | 只对 CI 可起的补语义，其余明确标注「仅编译」，不承诺语义 |
| S3 族仅 fake | 真实桶条件 PUT 语义可能与 fake 不同 | P1-1 中列为独立确认项，必要时申请测试桶 |
| schedule CI 成本 | 107 仓定时跑会消耗 Actions 额度 | 只给 6 个核心仓加 weekly |

---

## 七、与既有文档的关系

- 发布决策与已知限制基线：[2026-12-30-RELEASE_DECISION.md](2026-12-30-RELEASE_DECISION.md)
- 本轮实际发布结果：[2026-12-30-RELEASE_RECORD.md](2026-12-30-RELEASE_RECORD.md)
- 能力声明口径（哪些能力是「声称」、哪些有语义证据）：`go-storage-lock/docs/CURRENT_CAPABILITIES.md`
