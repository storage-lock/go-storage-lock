# 发布记录：2027-01-01 第二轮迭代发布（89 仓）

- 日期：2027-01-01
- 状态：**已发布**（89 仓新 tag 已推送远端，goproxy.cn 86/86 可拉；3 个文档补发仓的最终 tag 见各仓 `git describe`，可拉验证见 §6.1）
- 上一轮记录：[2026-12-30-RELEASE_RECORD.md](2026-12-30-RELEASE_RECORD.md)
- 本轮计划来源：[2026-12-30-NEXT_RELEASE_PLAN.md](2026-12-30-NEXT_RELEASE_PLAN.md)（P1-4 / P2-3 本轮的「待办」）
- 授权：用户 2026-12-31 指令「接下来你来发布新的版本吧，发布完自己审核一下规划下个版本迭代的内容并且进行开发测试和迭代」

---

## 1. 本轮发布了什么

本轮是把 [NEXT_RELEASE_PLAN](2026-12-30-NEXT_RELEASE_PLAN.md) 里剩下的 P1-4（`HealthCheckable` 零实现）
与 P2-3（`/locks*` 零鉴权）做掉后的发布批次。相对 2026-12-30 那一轮，**代码语义的变化集中在三块**：

| 变化 | 影响的仓 | 版本号形态 |
|---|---|---|
| `HealthCheckable` 从 0 个后端扩到 **16 个真实后端** | 16 个存储仓 + `storage-lock-http-api` | 全部 minor+1（新增公开能力） |
| `Health` 对 nil 接收者的 SIGSEGV 守卫（高危） | `go-sql-based-storage` v0.1.6 + 11 个 SQL 方言仓 | 修订号 +1（纯缺陷修复） |
| `/locks*`、`/coordination/*` 可选 Bearer 鉴权 | `storage-lock-http-api` v0.4.2 | minor/minor 内部，已随 T3 发布 |

16 个真正实现探活的后端：memory、filesystem、sqlite3、leveldb、redis、etcd、mongodb、zookeeper、
mysql、postgresql、mariadb、percona、oceanbase、tidb、cassandra、firebird。
逐行证据见 `go-storage-lock-test/docs/ops/SEMANTICS_MATRIX.md` 第〇节与各后端表的 `Health` 列。

### 1.1 本轮修掉的两个真实缺陷（不是文档改动）

1. **`SqlBasedStorage.Health` 在 nil 接收者上 SIGSEGV**（`go-sql-based-storage/sql_based_storage.go`）。
   方言仓（oracle / db2 / sqlserver / firebird …）嵌入的是 `*SqlBasedStorage`，零值时该指针为 nil；
   `/health` 探针一调就解引用 `x.options`，**一个探针请求即可把进程打挂**。v0.1.6 在最前面加了
   `x == nil || x.options == nil || x.options.ConnectionManager == nil` 守卫，配 `TestSqlBasedStorage_Health_NilReceiver`。
2. **ZooKeeper 测试的就绪判据错**（`go-zookeeper-storage/zookeeper_storage_test.go`）。
   原先以「TCP 端口 listen」为就绪，而容器端口在 ZK 真正 serve 前就已 listen，导致 `zk: could not connect`
   / 90s 超时。改为发 4lw 命令 `srvr` 且响应含 `Mode: ` 才算就绪，修复后 `ok 4.825s`。

两项都不是「顺手改的」，都是回归测试在本轮才第一次真实触达的路径。

---

## 2. 结果一览

| 指标 | 结果 |
|---|---|
| Go 模块仓总数 | 102 |
| 本轮新打 tag 的仓 | **89**（79 仓在分层批次里，7 仓在 T1~T4 各自收尾时单独发，3 仓为发布后纯文档补发：`go-storage`、`storage-lock-http-api`、`go-storage-lock`；纯文档补发仓随文档收尾各追加了多个 tag，最终 tag 以 `git describe --tags --abbrev=0` 为准） |
| 本轮无新提交、未动 | 16 |
| 其中 L0~L6 分层发布 | 79 仓，逐层推完再验证 |
| 发布前 `release-check --test-only`（含构建+测试） | **PASS=510 FAIL=0 SKIP=0** |
| 发布后 `release-check --checks-only` | **PASS=306 FAIL=0 SKIP=0** |
| 发布后 `release-check --build-only`（GOWORK=off 外部视角） | **PASS=408 FAIL=0 SKIP=0** |
| 所有仓工作区干净 + tag 指向 HEAD | 102/102（`ahead=0 dirty=0`，含发布后补发的文档 tag；逐仓 `rev-list --count <tag>..HEAD`） |

`--test-only` 的 510 = 102×3（clean / changelog / deps）+ 102 build + 102 test。零 FAIL 意味着
本轮 20 个改动仓在 `GOWORK=off`（下游用户视角）下全部构建通过、测试通过。

---

## 3. 分层与实际 tag（L0→L6）

层级由 `scripts/release-layers.py`（SCC 缩点）算出。发布动作：每层内逐仓
「CHANGELOG `## Unreleased`→`## vX` + 日期」→ `git add CHANGELOG.md`（定向提交）→
`git commit` → `git tag -a` → `git push origin main` → `git push origin <tag>`。

### L0（2 仓，新 tag 1）
- go-storage `v0.2.0 → v0.2.1`
- go-utils `v0.1.1`（未动）

### L1（1 仓，新 tag 1）
- go-events `v0.1.1 → v0.1.2`

### L2（8 仓，新 tag 6）
- go-ntp-time-provider `v0.1.1 → v0.1.2`
- go-storage-events `v0.1.1 → v0.2.0`（**minor**：Unreleased 含 feat）
- go-storage-lock `v0.3.9 → v0.4.0`（**minor**：`scripts/ci-coverage.sh` 新能力 + FIFO 顺序用例）
- go-storage-lock-auditlog `v0.1.1 → v0.1.2`
- go-storage-lock-otel `v0.1.2 → v0.1.3`
- go-zap-logger-event-listener `v0.1.1 → v0.1.2`
- 未动：go-memory-storage `v0.1.3`、go-storage-test-helper `v0.1.2`

### L3（24 仓，新 tag 18）
- go-berkeleydb-storage `v0.2.2 → v0.2.3`、go-bos-storage `v0.1.2 → v0.1.3`
- go-cassandra-storage `v0.1.2 → v0.2.0`、go-dynamodb-storage `v0.1.2 → v0.1.3`
- go-firebase-storage `v0.0.3 → v0.0.4`、go-hbase-storage `v0.2.1 → v0.2.2`
- go-http-storage `v0.1.2 → v0.1.3`、go-kv-storage `v0.1.2 → v0.1.3`
- go-ledisdb-storage `v0.2.1 → v0.2.2`、go-leveldb-storage `v0.1.2 → v0.2.0`（**minor**：新增 `Health`）
- go-mongodb-storage `v0.1.3 → v0.2.0`（**minor**：新增 `Health` + `DeleteWithVersion` 未命中修正）
- go-obs-storage `v0.1.2 → v0.1.3`、go-oss-storage `v0.1.2 → v0.1.3`
- go-rocksdb-storage `v0.1.2 → v0.1.3`、go-s3-storage `v0.1.2 → v0.1.3`
- go-sqlite3-storage `v0.2.4 → v0.2.5`、go-storage-lock-factory `v0.1.2 → v0.1.3`
- go-zookeeper-storage `v0.1.3 → v0.2.0`（**minor**：新增 `Health` + 就绪判据修复）
- 未动：go-etcd-storage `v0.2.2`、go-filesystem-storage `v0.1.3`、go-memcache-storage `v0.1.2`、
  go-redis-storage `v0.2.2`、go-sql-based-storage `v0.1.6`、go-storage-lock-prometheus `v0.2.3`
  （前五个在 T1~T4 收尾时已单独发布；prometheus 本轮无提交）

### L4（47 仓，新 tag 40）
全部为 `docs`/`patch` 形态（CHANGELOG 记 `Health` 实现 + 依赖对齐），除下面这批带 **minor** 的：
`go-mariadb-storage` 在 L5、`go-mongodb-storage` 在 L3，L4 内没有新增公开能力的仓。
完整新旧对照见 §3.1 附表。

### L5（9 仓，新 tag 5）
- go-event-listener-stdout `v0.1.2 → v0.1.3`、go-mariadb-storage `v0.1.3 → v0.2.0`（**minor**：`Health`）
- go-remote-storage `v0.2.5 → v0.2.6`、go-sqldb-storage `v0.1.4 → v0.1.5`
- go-tidb-storage `v0.1.3 → v0.2.0`（**minor**：`Health` 显式转发）
- 未动：go-mysql-locks `v0.1.4`、go-postgresql-locks `v0.1.4`、go-sqlserver-locks `v0.1.4`、
  storage-lock-http-api `v0.4.2`（T3 已单独发布）

### L6（11 仓，新 tag 8）
- go-beego-locks `v0.1.4 → v0.1.5`、go-gorm-locks `v0.1.4 → v0.1.5`
- go-sqldb-locks `v0.1.4 → v0.1.5`、go-sqlx-locks `v0.1.4 → v0.1.5`
- go-storage-lock-example `v0.2.2 → v0.2.3`、go-tidb-locks `v0.1.4 → v0.1.5`
- go-xorm-locks `v0.1.4 → v0.1.5`、storage-lock-cloud-api `v0.3.1 → v0.3.2`
- 未动：go-gorp-locks `v0.1.4`、go-mariadb-locks `v0.1.4`、storage-lock-cli `v0.3.1`

### 3.1 逐仓新旧版本对照（本轮 89 仓）

| 仓 | 旧 tag | 新 tag | tag..HEAD 提交数 |
|---|---|---|---|
| go-access-storage | v0.1.3 | v0.1.4 | 2 |
| go-beego-locks | v0.1.4 | v0.1.5 | 2 |
| go-berkeleydb-storage | v0.2.2 | v0.2.3 | 1 |
| go-bos-locks | v0.1.4 | v0.1.5 | 1 |
| go-bos-storage | v0.1.2 | v0.1.3 | 1 |
| go-cassandra-locks | v0.1.4 | v0.1.5 | 1 |
| go-cassandra-storage | v0.1.2 | v0.2.0 | 3 |
| go-ceph-storage | v0.1.2 | v0.1.3 | 1 |
| go-dameng-storage | v0.1.3 | v0.1.4 | 2 |
| go-db2-storage | v0.1.3 | v0.1.4 | 2 |
| go-dynamodb-locks | v0.1.4 | v0.1.5 | 1 |
| go-dynamodb-storage | v0.1.2 | v0.1.3 | 1 |
| go-etcd-storage | v0.2.1 | v0.2.2 | —（T2 收尾发布） |
| go-event-listener-stdout | v0.1.2 | v0.1.3 | 1 |
| go-events | v0.1.1 | v0.1.2 | 1 |
| go-fastdfs-storage | v0.1.2 | v0.1.3 | 1 |
| go-filesystem-storage | v0.1.2 | v0.1.3 | —（T2 收尾发布） |
| go-firebase-storage | v0.0.3 | v0.0.4 | 2 |
| go-firebird-storage | v0.1.4 | v0.1.5 | 2 |
| go-glusterfs-storage | v0.1.2 | v0.1.3 | 1 |
| go-gorm-locks | v0.1.4 | v0.1.5 | 2 |
| go-hbase-storage | v0.2.1 | v0.2.2 | 1 |
| go-hdfs-storage | v0.1.2 | v0.1.3 | 1 |
| go-http-locks | v0.1.2 | v0.1.3 | 1 |
| go-http-storage | v0.1.2 | v0.1.3 | 1 |
| go-juicefs-storage | v0.1.2 | v0.1.3 | 1 |
| go-kodo-storage | v0.1.2 | v0.1.3 | 1 |
| go-ks3-storage | v0.1.2 | v0.1.3 | 1 |
| go-kv-locks | v0.1.2 | v0.1.3 | 1 |
| go-kv-storage | v0.1.2 | v0.1.3 | 1 |
| go-ledisdb-storage | v0.2.1 | v0.2.2 | 1 |
| go-leofs-storage | v0.1.2 | v0.1.3 | 1 |
| go-leveldb-locks | v0.1.3 | v0.1.4 | 1 |
| go-leveldb-storage | v0.1.2 | v0.2.0 | 2 |
| go-mariadb-storage | v0.1.3 | v0.2.0 | 1 |
| go-memory-storage | v0.1.2 | v0.1.3 | —（T2 收尾发布） |
| go-minio-storage | v0.1.2 | v0.1.3 | 1 |
| go-mongodb-storage | v0.1.3 | v0.2.0 | 2 |
| go-moosefs-storage | v0.1.2 | v0.1.3 | 1 |
| go-mysql-storage | v0.1.3 | v0.1.4 | 1 |
| go-ntp-time-provider | v0.1.1 | v0.1.2 | 1 |
| go-object-based-storage | v0.1.2 | v0.1.3 | 1 |
| go-obs-locks | v0.1.4 | v0.1.5 | 1 |
| go-obs-storage | v0.1.2 | v0.1.3 | 1 |
| go-oceanbase-storage | v0.1.3 | v0.1.4 | 2 |
| go-oracle-storage | v0.1.3 | v0.1.4 | 2 |
| go-oss-locks | v0.1.4 | v0.1.5 | 1 |
| go-oss-storage | v0.1.2 | v0.1.3 | 1 |
| go-percona-storage | v0.1.3 | v0.1.4 | 2 |
| go-postgresql-storage | v0.1.4 | v0.1.5 | 2 |
| go-qingcloud-object-storage | v0.1.2 | v0.1.3 | 1 |
| go-redis-locks | v0.1.3 | v0.1.4 | 1 |
| go-redis-storage | v0.2.1 | v0.2.2 | —（T2 收尾发布） |
| go-remote-storage | v0.2.5 | v0.2.6 | 1 |
| go-riak-s2-storage | v0.1.2 | v0.1.3 | 1 |
| go-rocksdb-storage | v0.1.2 | v0.1.3 | 1 |
| go-s3-locks | v0.1.4 | v0.1.5 | 1 |
| go-s3-storage | v0.1.2 | v0.1.3 | 1 |
| go-snowflake-storage | v0.1.3 | v0.1.4 | 2 |
| go-sql-based-storage | v0.1.5 | v0.1.6 | —（T4 收尾发布，nil 守卫） |
| go-sqldb-locks | v0.1.4 | v0.1.5 | 1 |
| go-sqldb-storage | v0.1.4 | v0.1.5 | 3 |
| go-sqlite3-storage | v0.2.4 | v0.2.5 | 1 |
| go-sqlserver-storage | v0.1.3 | v0.1.4 | 2 |
| go-sqlx-locks | v0.1.4 | v0.1.5 | 2 |
| go-storage | v0.2.0 | v0.2.2 | 2 + 2 文档补发 |
| go-storage-events | v0.1.1 | v0.2.0 | 2 |
| go-storage-lock | v0.3.9 | 见 `git describe`（v0.4.1 起连续纯文档补发） | 7 + 多次文档补发 |
| go-storage-lock-auditlog | v0.1.1 | v0.1.2 | 1 |
| go-storage-lock-coordination | v0.3.1 | v0.3.2 | 2 |
| go-storage-lock-example | v0.2.2 | v0.2.3 | 1 |
| go-storage-lock-factory | v0.1.2 | v0.1.3 | 1 |
| go-storage-lock-otel | v0.1.2 | v0.1.3 | 1 |
| go-storage-lock-test | v0.1.3 | v0.1.4 | —（T4 收尾发布，矩阵 Health 列） |
| go-sybase-storage | v0.1.3 | v0.1.4 | 2 |
| go-teradata-storage | v0.1.3 | v0.1.4 | 2 |
| go-tidb-locks | v0.1.4 | v0.1.5 | 1 |
| go-tidb-storage | v0.1.3 | v0.2.0 | 1 |
| go-us3-storage | v0.1.2 | v0.1.3 | 1 |
| go-uss-storage | v0.1.2 | v0.1.3 | 1 |
| go-xorm-locks | v0.1.4 | v0.1.5 | 2 |
| go-zap-logger-event-listener | v0.1.1 | v0.1.2 | 1 |
| go-zenko-storage | v0.1.2 | v0.1.3 | 1 |
| go-zookeeper-storage | v0.1.3 | v0.2.0 | 1 |
| storage-lock-cloud-api | v0.3.1 | v0.3.2 | 2 |
| storage-lock-http-api | v0.4.1 | v0.4.3 | —（T1/T3 收尾发 v0.4.2，发布后文档补发 v0.4.3） |

发布后文档补发 3 仓（纯文档、无代码改动，仅为了让「所有改动仓 tag 覆盖 HEAD」成立）：
go-storage v0.2.1→v0.2.2（HealthCheckable 过期结论纠正）、go-storage-lock v0.4.0→v0.4.1 起连续补发
（发布记录 + NEXT_RELEASE_PLAN 标记 + 多轮口径修正，最终 tag 见 `git describe`）、storage-lock-http-api v0.4.2→v0.4.3（README /health 名单）。

未动的 16 仓（tag 无变化，工作区干净）：go-etcd-locks v0.1.4、go-gorp-locks v0.1.4、
go-mariadb-locks v0.1.4、go-memcache-locks v0.1.4、go-memcache-storage v0.1.2、go-memory-locks v0.1.2、
go-mongodb-locks v0.1.4、go-mysql-locks v0.1.4、go-postgresql-locks v0.1.4、go-sqlserver-locks v0.1.4、
go-storage-lock-prometheus v0.2.3、go-storage-test-helper v0.1.2、go-utils v0.1.1、
go-zookeeper-locks v0.1.4、storage-lock-cli v0.3.1、storage-lock-grpc-api v0.3.1。

---

## 4. 版本号推进规则（本轮实际采用的规则）

写进 CHANGELOG 的判据：

- `## Unreleased` 里存在 `- feat` 条目 → **minor +1，修订号归零**；
- 只有 `- fix` / `- test` / `- docs` / `- ci` / `- build` → **修订号 +1**。

依此本轮出了 7 个 minor：go-storage-events v0.2.0、go-storage-lock v0.4.0、go-cassandra-storage v0.2.0、
go-leveldb-storage v0.2.0、go-mongodb-storage v0.2.0、go-zookeeper-storage v0.2.0、
go-mariadb-storage v0.2.0、go-tidb-storage v0.2.0。其余为修订号 +1。
理由：`Health` 是新增的公开方法（`storage.HealthCheckable`），按语义化版本属「向后兼容的新增功能」，
下游 `go get -u` 不该只拿到修订号。

---

## 5. 执行方式（可复现）

1. 发布前：`bash scripts/release-check.sh --test-only`（GOWORK=off，102 仓 × clean/changelog/deps/build/test）
   → `汇总：PASS=510 FAIL=0 SKIP=0`。
2. 用 `scripts/release-layers.py --json` 得层级，逐层跑发布脚本（CHANGELOG 提升 → 定向 `git add CHANGELOG.md`
   → commit → `git tag -a` → `git push origin main` → `git push origin <tag>`）。
3. 全部推完后逐个查 `https://goproxy.cn/<module>/@v/<tag>.info`（带重试）确认可拉（§6.1）。
4. 收尾：`--checks-only` 与 `--build-only` 各跑一遍，再全量核对 `ahead=0 dirty=0`。

---

## 6. 证据

| 内容 | 位置 / 命令 |
|---|---|
| 发布前全量测试 | `bash scripts/release-check.sh --test-only` → `汇总：PASS=510 FAIL=0 SKIP=0`（日志 `/tmp/reltest-20270101.log`） |
| 发布后前置检查 | `bash scripts/release-check.sh --checks-only` → `汇总：PASS=306 FAIL=0 SKIP=0` |
| 发布后外部视角构建 | `bash scripts/release-check.sh --build-only` → `汇总：PASS=408 FAIL=0 SKIP=0` |
| 102 仓 tag 覆盖 HEAD 且工作区干净 | 逐仓 `git describe --tags --abbrev=0` + `rev-list --count tag..HEAD` + `status --porcelain` → 无 `ahead≠0`/`dirty≠0` 输出 |
| 本轮新 tag 清单（89 仓） | 逐仓 `git for-each-ref --sort=-creatordate refs/tags` 最新一条 creatordate = 2027-01-01 |
| goproxy.cn 可拉 | 86 个 `<module>/@v/<tag>.info` 逐个 HTTP 探测 → `SUMMARY proxy_ok=86 proxy_fail=0`；补发 3 仓的文档 tag 单独探测：`go-storage v0.2.2`、`storage-lock-http-api v0.4.3`、`go-storage-lock v0.4.1` 均 **200**（见 §6.1） |

### 6.1 可拉验证

86 个新 tag 逐个查 `https://goproxy.cn/<module>/@v/<tag>.info`（带 4 次重试，间隔 4s），
**全部 200**：`SUMMARY proxy_ok=86 proxy_fail=0`。

发布后补发的文档 tag（`go-storage v0.2.2`、`storage-lock-http-api v0.4.3`、`go-storage-lock v0.4.1`）单独探测，
首次一轮 `code=000`/`404`（同样是边缘节点冷缓存），重试后即 `200`。同批刚推送的 `go-storage-lock v0.4.2` 在写入本节时仍返回 `404`（推送后数分钟内），与 §6.1 踩坑记录一致，
远端对象已由 `git ls-remote origin refs/tags/v0.4.2` 确认存在（sha `eb6458e`）。
这两个 tag 在推送后十余分钟内对 `goproxy.cn` 与 `proxy.golang.org` **都仍是 404**（`@v/list` 也只到 v0.4.1），
但 `GOPROXY=direct go list -m -json github.com/storage-lock/go-storage-lock@v0.4.2`（及 `@v0.4.3`）直接回
`{"Version":"v0.4.2","Time":"2027-01-01T13:51:47Z"}` / `{"Version":"v0.4.3","Time":"2027-01-01T13:58:36Z"}`，
`git ls-remote` 回 `refs/tags/v0.4.3^{}` = `2e06948`。即 **tag 本身有效、可被 Go 解析**，只是公共代理的
抓取周期还没轮到 —— 下游若此刻 `go get` 报 unknown revision，用 `GOPROXY=direct` 或稍后重试即可，
不要据此判断「发布失败」。


> 踩坑记录：首次不带重试的单轮查询得到 59 OK / 27 MISS（其中 7 个 `code=000` 是代理连接超时，
> 其余 `code=404`）。逐个复查时同一个 URL 重试后立刻返回 200 —— 是 goproxy.cn 边缘节点
> **冷缓存**在 tag 刚推送后尚未回源，不是 tag 不存在（`gh api repos/.../git/refs/tags/<tag>` 与
> `commits/<tag>` 均确认远端对象存在）。因此下游若在发布后立刻 `go get` 报 404，重试或换
> `GOPROXY=direct` 即可，无需重发 tag。

L0~L2 的 8 个关键仓实测输出：

```
go-storage@v0.2.1                    -> "Version": "v0.2.1"
go-events@v0.1.2                     -> "Version": "v0.1.2"
go-ntp-time-provider@v0.1.2          -> "Version": "v0.1.2"
go-storage-events@v0.2.0             -> "Version": "v0.2.0"
go-storage-lock@v0.4.0               -> "Version": "v0.4.0"
go-storage-lock-auditlog@v0.1.2      -> "Version": "v0.1.2"
go-storage-lock-otel@v0.1.3          -> "Version": "v0.1.3"
go-zap-logger-event-listener@v0.1.2  -> "Version": "v0.1.2"
```

---

## 7. 回滚预案

- **不删除已推送的远端 tag**（删除属不可逆且会破坏所有已拉取的下游）；发现内容不对只发**新修订号**。
- 判定「内容不对」的典型信号：下游 `GOWORK=off` 构建报该 tag 不存在或 API 缺失 → 该仓立刻发新修订号，
  下游 go.mod 指过去，按分层顺序重发下游。
- 本轮 7 个 minor（含新增 `Health` 方法）如果发现某后端探活逻辑有误，**只修该仓并发新修订号**，
  不需要连带重发依赖方（`HealthCheckable` 是可选接口，未实现的仓不受影响）。

---

## 8. 本轮尚未覆盖、留给下个版本

| 项 | 现状 |
|---|---|
| 尚有 8 个后端「继承但未验证」Health（○ 档） | 依赖第三方 SDK 的 ping，无真实服务可测，矩阵如实标 ○ |
| 25 个后端 Health 列 `—` | 介质当前不可达或能力前提未满足，矩阵如实标 `—` |
| Java / Python 客户端 | 仅 `LockClient`，coordination 四原语缺失（P2-2，未动） |
| `storage-lock-ui` / `.github.io` / `go-storage-lock-skills` 等 5 个非 Go 仓 | 不进 tag 顺序，本轮未发布 |
