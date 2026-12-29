# 发布记录：2026-12-30 全生态重打 tag

- 日期：2026-12-30
- 状态：**已发布**（95 仓新 tag 已推送远端，`goproxy.cn` 全部可拉）
- 前置文档：[2026-12-30-RELEASE_PLAN.md](2026-12-30-RELEASE_PLAN.md)（分层与顺序）、[2026-12-30-RELEASE_DECISION.md](2026-12-30-RELEASE_DECISION.md)（go/no-go）
- 授权：用户 2026-12-30 明确指示「你来发布新的版本」后执行；打 tag / push 均按本文附表。

---

## 1. 本次结果一览

| 指标 | 结果 |
|---|---|
| Go 仓总数 | 102 |
| 有新提交、本轮重打 tag | **95** |
| 无新提交、未动 | 7 |
| 分层次数 | L0..L8 逐层串行，每层推完即验证可拉 |
| `goproxy.cn` 可拉验证 | 95/95 成功（`go list -m -json module@tag`，全部 attempt 1） |
| `release-check --checks-only` | PASS=306 FAIL=0 SKIP=0 |
| `release-check --build-only`（GOWORK=off，外部视角） | PASS=408 FAIL=0 SKIP=0 |

无新提交未动的 7 仓：`go-events@v0.1.0`、`go-ntp-time-provider@v0.1.0`、`go-storage-events@v0.1.0`、`go-storage-lock-auditlog@v0.1.0`、`go-zap-logger-event-listener@v0.1.0`、`go-storage-lock-coordination@v0.3.0`、`go-mongodb-storage@v0.1.2`。

> `go-storage-lock-coordination@v0.3.0` 是本轮最先单独发布的硬阻塞解除（在此之前 http-api / cloud-api 在 `GOWORK=off` 下 `sem.AdoptPermit undefined`）。
>
> 收尾补充：本文件入库后，`go-storage-lock` 在 v0.3.3 之外又发了 **v0.3.4**（仅文档：本发布记录 + 索引），
> 使该仓 tag 覆盖到 `main` 最新提交，`release-check` 的 changelog 前置检查继续保持 FAIL=0。
> go-storage-lock 因此本轮共两个 tag：`v0.3.3`（代码修复）、`v0.3.4`（文档）。

---

## 2. 分层发布顺序与实际 tag

逐层串行：某层全部推完后，对该层每个新 tag 用
`GOWORK=off GOPROXY=https://goproxy.cn,direct GOPRIVATE= GONOSUMDB= go list -m -json <module>@<tag>`
确认 goproxy.cn 可拉，再进入下一层。

### L0（2 仓）
本轮新打 tag： go-storage@v0.2.0、go-utils@v0.1.1

### L1（1 仓）
无新提交未动： go-events@v0.1.0

### L2（5 仓）
本轮新打 tag： go-storage-lock-otel@v0.1.1
无新提交未动： go-ntp-time-provider@v0.1.0、go-storage-events@v0.1.0、go-storage-lock-auditlog@v0.1.0、go-zap-logger-event-listener@v0.1.0

### L3（2 仓）
本轮新打 tag： go-storage-lock@v0.3.3、go-storage-lock-prometheus@v0.2.2

### L4（9 仓）
本轮新打 tag： go-berkeleydb-storage@v0.2.1、go-filesystem-storage@v0.1.1、go-firebase-storage@v0.0.2、go-hbase-storage@v0.2.0、go-memory-storage@v0.1.1、go-sql-based-storage@v0.1.2、go-storage-lock-factory@v0.1.1、go-storage-test-helper@v0.1.1
无新提交未动： go-mongodb-storage@v0.1.2

### L5（33 仓）
本轮新打 tag： go-access-storage@v0.1.2、go-bos-storage@v0.1.1、go-cassandra-storage@v0.1.1、go-dameng-storage@v0.1.2、go-db2-storage@v0.1.2、go-dynamodb-storage@v0.1.1、go-etcd-storage@v0.2.0、go-firebird-storage@v0.1.2、go-http-storage@v0.1.1、go-kv-storage@v0.1.1、go-ledisdb-storage@v0.2.0、go-leveldb-storage@v0.1.1、go-memcache-storage@v0.1.1、go-memory-locks@v0.1.1、go-mongodb-locks@v0.1.3、go-mysql-storage@v0.1.2、go-obs-storage@v0.1.1、go-oceanbase-storage@v0.1.2、go-oracle-storage@v0.1.2、go-oss-storage@v0.1.1、go-percona-storage@v0.1.2、go-postgresql-storage@v0.1.3、go-redis-storage@v0.2.0、go-rocksdb-storage@v0.1.1、go-s3-storage@v0.1.1、go-snowflake-storage@v0.1.2、go-sqlite3-storage@v0.2.2、go-sqlserver-storage@v0.1.2、go-sybase-storage@v0.1.2、go-teradata-storage@v0.1.2、go-zookeeper-storage@v0.1.1、storage-lock-grpc-api@v0.3.0
无新提交未动： go-storage-lock-coordination@v0.3.0

### L6（38 仓）
本轮新打 tag： go-bos-locks@v0.1.3、go-cassandra-locks@v0.1.3、go-ceph-storage@v0.1.1、go-dynamodb-locks@v0.1.3、go-etcd-locks@v0.1.3、go-event-listener-stdout@v0.1.1、go-fastdfs-storage@v0.1.1、go-glusterfs-storage@v0.1.1、go-hdfs-storage@v0.1.1、go-http-locks@v0.1.1、go-juicefs-storage@v0.1.1、go-kodo-storage@v0.1.1、go-ks3-storage@v0.1.1、go-kv-locks@v0.1.1、go-leofs-storage@v0.1.1、go-leveldb-locks@v0.1.2、go-mariadb-storage@v0.1.2、go-memcache-locks@v0.1.3、go-minio-storage@v0.1.1、go-moosefs-storage@v0.1.1、go-mysql-locks@v0.1.3、go-object-based-storage@v0.1.1、go-obs-locks@v0.1.3、go-oss-locks@v0.1.3、go-postgresql-locks@v0.1.3、go-qingcloud-object-storage@v0.1.1、go-redis-locks@v0.1.2、go-riak-s2-storage@v0.1.1、go-s3-locks@v0.1.3、go-sqldb-storage@v0.1.3、go-sqlserver-locks@v0.1.3、go-storage-lock-test@v0.1.2、go-tidb-storage@v0.1.2、go-us3-storage@v0.1.1、go-uss-storage@v0.1.1、go-zenko-storage@v0.1.1、go-zookeeper-locks@v0.1.3、storage-lock-http-api@v0.4.0

### L7（10 仓）
本轮新打 tag： go-beego-locks@v0.1.3、go-gorm-locks@v0.1.3、go-gorp-locks@v0.1.3、go-mariadb-locks@v0.1.3、go-remote-storage@v0.2.4、go-sqldb-locks@v0.1.3、go-sqlx-locks@v0.1.3、go-storage-lock-example@v0.2.0、go-tidb-locks@v0.1.3、go-xorm-locks@v0.1.3

### L8（2 仓）
本轮新打 tag： storage-lock-cli@v0.3.0、storage-lock-cloud-api@v0.3.0

---

## 3. 逐仓新旧版本对照

| 仓 | 旧 tag | 新 tag | 未发布提交 |
|---|---|---|---|
| go-access-storage | v0.1.1 | v0.1.2 | 1 |
| go-beego-locks | v0.1.2 | v0.1.3 | 1 |
| go-berkeleydb-storage | v0.2.0 | v0.2.1 | 1 |
| go-bos-locks | v0.1.2 | v0.1.3 | 1 |
| go-bos-storage | v0.1.0 | v0.1.1 | 1 |
| go-cassandra-locks | v0.1.2 | v0.1.3 | 2 |
| go-cassandra-storage | v0.1.0 | v0.1.1 | 1 |
| go-ceph-storage | v0.1.0 | v0.1.1 | 1 |
| go-dameng-storage | v0.1.1 | v0.1.2 | 1 |
| go-db2-storage | v0.1.1 | v0.1.2 | 1 |
| go-dynamodb-locks | v0.1.2 | v0.1.3 | 2 |
| go-dynamodb-storage | v0.1.0 | v0.1.1 | 1 |
| go-etcd-locks | v0.1.2 | v0.1.3 | 2 |
| go-etcd-storage | v0.1.1 | v0.2.0 | 3 |
| go-event-listener-stdout | v0.1.0 | v0.1.1 | 1 |
| go-fastdfs-storage | v0.1.0 | v0.1.1 | 1 |
| go-filesystem-storage | v0.1.0 | v0.1.1 | 1 |
| go-firebase-storage | v0.0.1 | v0.0.2 | 1 |
| go-firebird-storage | v0.1.1 | v0.1.2 | 1 |
| go-glusterfs-storage | v0.1.0 | v0.1.1 | 1 |
| go-gorm-locks | v0.1.2 | v0.1.3 | 1 |
| go-gorp-locks | v0.1.2 | v0.1.3 | 1 |
| go-hbase-storage | v0.1.0 | v0.2.0 | 3 |
| go-hdfs-storage | v0.1.0 | v0.1.1 | 1 |
| go-http-locks | v0.1.0 | v0.1.1 | 1 |
| go-http-storage | v0.1.0 | v0.1.1 | 1 |
| go-juicefs-storage | v0.1.0 | v0.1.1 | 1 |
| go-kodo-storage | v0.1.0 | v0.1.1 | 1 |
| go-ks3-storage | v0.1.0 | v0.1.1 | 1 |
| go-kv-locks | v0.1.0 | v0.1.1 | 1 |
| go-kv-storage | v0.1.0 | v0.1.1 | 1 |
| go-ledisdb-storage | v0.1.0 | v0.2.0 | 2 |
| go-leofs-storage | v0.1.0 | v0.1.1 | 1 |
| go-leveldb-locks | v0.1.1 | v0.1.2 | 1 |
| go-leveldb-storage | v0.1.0 | v0.1.1 | 1 |
| go-mariadb-locks | v0.1.2 | v0.1.3 | 2 |
| go-mariadb-storage | v0.1.1 | v0.1.2 | 1 |
| go-memcache-locks | v0.1.2 | v0.1.3 | 2 |
| go-memcache-storage | v0.1.0 | v0.1.1 | 1 |
| go-memory-locks | v0.1.0 | v0.1.1 | 1 |
| go-memory-storage | v0.1.0 | v0.1.1 | 1 |
| go-minio-storage | v0.1.0 | v0.1.1 | 1 |
| go-mongodb-locks | v0.1.2 | v0.1.3 | 1 |
| go-moosefs-storage | v0.1.0 | v0.1.1 | 1 |
| go-mysql-locks | v0.1.2 | v0.1.3 | 1 |
| go-mysql-storage | v0.1.1 | v0.1.2 | 1 |
| go-object-based-storage | v0.1.0 | v0.1.1 | 1 |
| go-obs-locks | v0.1.2 | v0.1.3 | 1 |
| go-obs-storage | v0.1.0 | v0.1.1 | 1 |
| go-oceanbase-storage | v0.1.1 | v0.1.2 | 1 |
| go-oracle-storage | v0.1.1 | v0.1.2 | 1 |
| go-oss-locks | v0.1.2 | v0.1.3 | 1 |
| go-oss-storage | v0.1.0 | v0.1.1 | 1 |
| go-percona-storage | v0.1.1 | v0.1.2 | 1 |
| go-postgresql-locks | v0.1.2 | v0.1.3 | 1 |
| go-postgresql-storage | v0.1.2 | v0.1.3 | 1 |
| go-qingcloud-object-storage | v0.1.0 | v0.1.1 | 1 |
| go-redis-locks | v0.1.1 | v0.1.2 | 2 |
| go-redis-storage | v0.1.0 | v0.2.0 | 4 |
| go-remote-storage | v0.2.3 | v0.2.4 | 2 |
| go-riak-s2-storage | v0.1.0 | v0.1.1 | 1 |
| go-rocksdb-storage | v0.1.0 | v0.1.1 | 1 |
| go-s3-locks | v0.1.2 | v0.1.3 | 1 |
| go-s3-storage | v0.1.0 | v0.1.1 | 1 |
| go-snowflake-storage | v0.1.1 | v0.1.2 | 1 |
| go-sql-based-storage | v0.1.1 | v0.1.2 | 2 |
| go-sqldb-locks | v0.1.2 | v0.1.3 | 1 |
| go-sqldb-storage | v0.1.2 | v0.1.3 | 1 |
| go-sqlite3-storage | v0.2.1 | v0.2.2 | 2 |
| go-sqlserver-locks | v0.1.2 | v0.1.3 | 1 |
| go-sqlserver-storage | v0.1.1 | v0.1.2 | 1 |
| go-sqlx-locks | v0.1.2 | v0.1.3 | 1 |
| go-storage | v0.1.1 | v0.2.0 | 4 |
| go-storage-lock | v0.3.2 | v0.3.3 | 2 |
| go-storage-lock-example | v0.1.0 | v0.2.0 | 1 |
| go-storage-lock-factory | v0.1.0 | v0.1.1 | 1 |
| go-storage-lock-otel | v0.1.0 | v0.1.1 | 1 |
| go-storage-lock-prometheus | v0.2.1 | v0.2.2 | 2 |
| go-storage-lock-test | v0.1.1 | v0.1.2 | 1 |
| go-storage-test-helper | v0.1.0 | v0.1.1 | 1 |
| go-sybase-storage | v0.1.1 | v0.1.2 | 1 |
| go-teradata-storage | v0.1.1 | v0.1.2 | 1 |
| go-tidb-locks | v0.1.2 | v0.1.3 | 1 |
| go-tidb-storage | v0.1.1 | v0.1.2 | 1 |
| go-us3-storage | v0.1.0 | v0.1.1 | 1 |
| go-uss-storage | v0.1.0 | v0.1.1 | 1 |
| go-utils | v0.1.0 | v0.1.1 | 1 |
| go-xorm-locks | v0.1.2 | v0.1.3 | 2 |
| go-zenko-storage | v0.1.0 | v0.1.1 | 2 |
| go-zookeeper-locks | v0.1.2 | v0.1.3 | 1 |
| go-zookeeper-storage | v0.1.0 | v0.1.1 | 1 |
| storage-lock-cli | v0.2.5 | v0.3.0 | 3 |
| storage-lock-cloud-api | v0.2.5 | v0.3.0 | 3 |
| storage-lock-grpc-api | v0.2.0 | v0.3.0 | 1 |
| storage-lock-http-api | v0.3.0 | v0.4.0 | 7 |

---

## 4. 执行方式（可复现）

1. 生成计划：`/tmp/t2/plan.json`（每仓旧 tag / 目标 tag / tag..HEAD 提交数 / 是否含 feat）。
2. CHANGELOG 收口：确认每仓 Unreleased 有真实条目，按 feat 提交是否存在决定次版本 +1 或修订 +1；
   把 Unreleased 提升为 `## <目标版本>` 独立段，清掉 93 仓历史遗留的
   `- build: 升级依赖到 go-storage/go-storage-lock v0.1.0` 占位行；
   对已有同名版本段但从未打 tag 的仓（go-etcd-storage / go-hbase-storage）并入已有段。
3. 定向提交：每仓只 `git add CHANGELOG.md` + `git commit`（禁止 `git add -A`）+ `git push origin main`。
4. 分层 tag：L0→L8 串行，`git tag -a <目标> -m "<目标>: N 个未发布提交（<旧> → <目标>）"` →
   `git push origin main` → `git push origin <目标>`；整层推完后逐个验证 goproxy.cn 可拉。
5. 收尾：全量 `--checks-only` 与 `--build-only`。

## 5. 回滚预案（承接 RELEASE_PLAN §5）

- **不删除已推送的远端 tag**（删除属不可逆且会破坏所有已拉取的下游）；发现内容不对只发**新修订号**。
- 判定「内容不对」的典型信号：下游 `GOWORK=off` 构建报该 tag 不存在或 API 缺失 → 该仓立刻发 `<目标>+0.0.1`（新修订号），
  下游 go.mod 指过去，按分层顺序重发下游。
- L4 环（memory-storage ↔ test-helper）必须同批：本轮两者都已同层发布成功。

---

## 6. 证据文件

| 内容 | 位置（本轮临时证据，未入库） |
|---|---|
| 95 仓 tag 指向 HEAD、7 仓无改动、102 仓工作区干净 | `/tmp/t2/tagverify.txt` 末行 `SUMMARY at_target=95 no_change_clean=7 bad=0` |
| 95 个新 tag 在 goproxy.cn 可拉 | `/tmp/t2/proxyverify.txt` 末行 `SUMMARY proxy_ok=95 proxy_fail=0` |
| 全量前置检查 | `/tmp/t2/checks-final.txt` 末行 `汇总：PASS=306 FAIL=0 SKIP=0` |
| 全量外部视角构建 | `/tmp/t2/build-final.txt`、`/tmp/t2/build-round2.txt`、`/tmp/t2/build-round3.txt` 末行均为 `汇总：PASS=408 FAIL=0 SKIP=0` |
