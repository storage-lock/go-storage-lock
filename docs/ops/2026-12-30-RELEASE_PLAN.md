# 发布计划：storage-lock 全生态（102 Go 模块仓 + 5 跨语言仓）

- 日期：2026-12-30
- 状态：草案（**尚未执行任何 tag/push**；打 tag 属对外发布，需用户明确授权后按本文顺序执行）
- 配套工具：`scripts/release-layers.py`（依赖分层）、`scripts/release-check.sh`（发布前自检）
- 结论摘要：生态当前处于「代码完成、版本待重打」状态。已完成能力迭代（记录级服务端租约、HTTP/Cloud 协调原语、真实介质语义套件）。阻塞对外发布的硬性问题只有两类：**go-storage-lock-coordination 新接口未发版**（连带 http-api / cloud-api 在 `GOWORK=off` 下编译失败）与 **3 条伪版本依赖**；其余 55 仓只是 tag 之后有新提交，按 L0→L8 顺序重打即可。

---

## 1. 依赖分层（由 scripts/release-layers.py 计算，SCC 缩点）

```
102 个 Go 模块仓；层级 0..8
开发期环：go-memory-storage <-> go-storage-test-helper（必须同批发布，二者同属 L4）
```

分层规则来自每仓 go.mod 的 require（含 indirect）。层级 L 的仓只能依赖层号任意方向的仓，发布顺序必须 L0 → L8 严格串行；同层内可并行。

| 层 | 仓数 | 代表仓 |
|---|---|---|
| L0 | 2 | go-storage、go-utils |
| L1 | 1 | go-events |
| L2 | 5 | go-ntp-time-provider、go-storage-events、go-storage-lock-auditlog、go-storage-lock-otel、go-zap-logger-event-listener |
| L3 | 2 | go-storage-lock、go-storage-lock-prometheus |
| L4 | 9 | 存储基类与工厂：berkeleydb/filesystem/firebase/hbase/memory/mongodb/sql-based-storage、factory、**storage-test-helper** |
| L5 | 33 | 全部存储后端（etcd/redis/s3/oss/…）、coordination、grpc-api、memory-locks |
| L6 | 37 | 全部 locks 封装、sqldb-storage、storage-lock-test、http-api |
| L7 | 10 | gorm/gorp/sqlx/xorm/beego/tidb/mariadb/sqlx 的 locks、remote-storage、example |
| L8 | 2 | storage-lock-cli、storage-lock-cloud-api |

---

## 2. 每仓当前 tag → 目标版本

规则：tag 之后有 `feat` 提交 → 次版本 +1；只有 `fix/docs/chore/test` → 修订 +1；tag 已含全部提交 → 不动。

**依赖必须先发**：如果 A 的新版本要被 B 仓 require，则 A 必须先打 tag 并确认可拉取，然后 B 仓把 go.mod 的 require 指向 A 的新 tag（B 自身目标版本只按本节规则算，不因依赖升级而额外跳号）。

**L0**（2 仓）

| 仓 | 当前 tag | 目标版本 | 依据 |
|---|---|---|---|
| go-storage | v0.1.1 | v0.2.0 | 含 feat 提交 → 次版本 +1 |
| go-utils | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |

**L1**（1 仓）

| 仓 | 当前 tag | 目标版本 | 依据 |
|---|---|---|---|
| go-events | v0.1.0 | v0.1.0（不动） | tag 已含全部提交 |

**L2**（5 仓）

| 仓 | 当前 tag | 目标版本 | 依据 |
|---|---|---|---|
| go-ntp-time-provider | v0.1.0 | v0.1.0（不动） | tag 已含全部提交 |
| go-storage-events | v0.1.0 | v0.1.0（不动） | tag 已含全部提交 |
| go-storage-lock-auditlog | v0.1.0 | v0.1.0（不动） | tag 已含全部提交 |
| go-storage-lock-otel | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-zap-logger-event-listener | v0.1.0 | v0.1.0（不动） | tag 已含全部提交 |

**L3**（2 仓）

| 仓 | 当前 tag | 目标版本 | 依据 |
|---|---|---|---|
| go-storage-lock | v0.3.2 | v0.3.3 | 仅 fix/docs/chore/test → 修订 +1 |
| go-storage-lock-prometheus | v0.2.1 | v0.2.2 | 仅 fix/docs/chore/test → 修订 +1 |

**L4**（9 仓）

| 仓 | 当前 tag | 目标版本 | 依据 |
|---|---|---|---|
| go-berkeleydb-storage | v0.2.0 | v0.2.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-filesystem-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-firebase-storage | v0.0.1 | v0.0.2 | 仅 fix/docs/chore/test → 修订 +1 |
| go-hbase-storage | v0.1.0 | v0.2.0 | 含 feat 提交 → 次版本 +1 |
| go-memory-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-mongodb-storage | v0.1.2 | v0.1.2（不动） | tag 已含全部提交 |
| go-sql-based-storage | v0.1.1 | v0.1.1（不动） | tag 已含全部提交 |
| go-storage-lock-factory | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-storage-test-helper | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |

**L5**（33 仓）

| 仓 | 当前 tag | 目标版本 | 依据 |
|---|---|---|---|
| go-access-storage | v0.1.1 | v0.1.1（不动） | tag 已含全部提交 |
| go-bos-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-cassandra-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-dameng-storage | v0.1.1 | v0.1.1（不动） | tag 已含全部提交 |
| go-db2-storage | v0.1.1 | v0.1.1（不动） | tag 已含全部提交 |
| go-dynamodb-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-etcd-storage | v0.1.1 | v0.2.0 | 含 feat 提交 → 次版本 +1 |
| go-firebird-storage | v0.1.1 | v0.1.1（不动） | tag 已含全部提交 |
| go-http-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-kv-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-ledisdb-storage | v0.1.0 | v0.2.0 | 含 feat 提交 → 次版本 +1 |
| go-leveldb-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-memcache-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-memory-locks | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-mongodb-locks | v0.1.2 | v0.1.3 | 仅 fix/docs/chore/test → 修订 +1 |
| go-mysql-storage | v0.1.1 | v0.1.1（不动） | tag 已含全部提交 |
| go-obs-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-oceanbase-storage | v0.1.1 | v0.1.1（不动） | tag 已含全部提交 |
| go-oracle-storage | v0.1.1 | v0.1.1（不动） | tag 已含全部提交 |
| go-oss-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-percona-storage | v0.1.1 | v0.1.1（不动） | tag 已含全部提交 |
| go-postgresql-storage | v0.1.2 | v0.1.2（不动） | tag 已含全部提交 |
| go-redis-storage | v0.1.0 | v0.2.0 | 含 feat 提交 → 次版本 +1 |
| go-rocksdb-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-s3-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-snowflake-storage | v0.1.1 | v0.1.1（不动） | tag 已含全部提交 |
| go-sqlite3-storage | v0.2.1 | v0.2.1（不动） | tag 已含全部提交 |
| go-sqlserver-storage | v0.1.1 | v0.1.1（不动） | tag 已含全部提交 |
| go-storage-lock-coordination | v0.2.0 | v0.3.0 | 含 feat 提交 → 次版本 +1 |
| go-sybase-storage | v0.1.1 | v0.1.1（不动） | tag 已含全部提交 |
| go-teradata-storage | v0.1.1 | v0.1.1（不动） | tag 已含全部提交 |
| go-zookeeper-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| storage-lock-grpc-api | v0.2.0 | v0.3.0 | 含 feat 提交 → 次版本 +1 |

**L6**（38 仓）

| 仓 | 当前 tag | 目标版本 | 依据 |
|---|---|---|---|
| go-bos-locks | v0.1.2 | v0.1.2（不动） | tag 已含全部提交 |
| go-cassandra-locks | v0.1.2 | v0.1.2（不动） | tag 已含全部提交 |
| go-ceph-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-dynamodb-locks | v0.1.2 | v0.1.2（不动） | tag 已含全部提交 |
| go-etcd-locks | v0.1.2 | v0.1.2（不动） | tag 已含全部提交 |
| go-event-listener-stdout | v0.1.0 | v0.1.0（不动） | tag 已含全部提交 |
| go-fastdfs-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-glusterfs-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-hdfs-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-http-locks | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-juicefs-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-kodo-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-ks3-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-kv-locks | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-leofs-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-leveldb-locks | v0.1.1 | v0.1.1（不动） | tag 已含全部提交 |
| go-mariadb-storage | v0.1.1 | v0.1.1（不动） | tag 已含全部提交 |
| go-memcache-locks | v0.1.2 | v0.1.2（不动） | tag 已含全部提交 |
| go-minio-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-moosefs-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-mysql-locks | v0.1.2 | v0.1.2（不动） | tag 已含全部提交 |
| go-object-based-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-obs-locks | v0.1.2 | v0.1.2（不动） | tag 已含全部提交 |
| go-oss-locks | v0.1.2 | v0.1.2（不动） | tag 已含全部提交 |
| go-postgresql-locks | v0.1.2 | v0.1.2（不动） | tag 已含全部提交 |
| go-qingcloud-object-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-redis-locks | v0.1.1 | v0.1.1（不动） | tag 已含全部提交 |
| go-riak-s2-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-s3-locks | v0.1.2 | v0.1.2（不动） | tag 已含全部提交 |
| go-sqldb-storage | v0.1.2 | v0.1.2（不动） | tag 已含全部提交 |
| go-sqlserver-locks | v0.1.2 | v0.1.2（不动） | tag 已含全部提交 |
| go-storage-lock-test | v0.1.1 | v0.1.2 | 仅 fix/docs/chore/test → 修订 +1 |
| go-tidb-storage | v0.1.1 | v0.1.1（不动） | tag 已含全部提交 |
| go-us3-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-uss-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-zenko-storage | v0.1.0 | v0.1.1 | 仅 fix/docs/chore/test → 修订 +1 |
| go-zookeeper-locks | v0.1.2 | v0.1.2（不动） | tag 已含全部提交 |
| storage-lock-http-api | v0.3.0 | v0.4.0 | 含 feat 提交 → 次版本 +1 |

**L7**（10 仓）

| 仓 | 当前 tag | 目标版本 | 依据 |
|---|---|---|---|
| go-beego-locks | v0.1.2 | v0.1.2（不动） | tag 已含全部提交 |
| go-gorm-locks | v0.1.2 | v0.1.2（不动） | tag 已含全部提交 |
| go-gorp-locks | v0.1.2 | v0.1.2（不动） | tag 已含全部提交 |
| go-mariadb-locks | v0.1.2 | v0.1.2（不动） | tag 已含全部提交 |
| go-remote-storage | v0.2.3 | v0.2.4 | 仅 fix/docs/chore/test → 修订 +1 |
| go-sqldb-locks | v0.1.2 | v0.1.2（不动） | tag 已含全部提交 |
| go-sqlx-locks | v0.1.2 | v0.1.2（不动） | tag 已含全部提交 |
| go-storage-lock-example | v0.1.0 | v0.2.0 | 含 feat 提交 → 次版本 +1 |
| go-tidb-locks | v0.1.2 | v0.1.2（不动） | tag 已含全部提交 |
| go-xorm-locks | v0.1.2 | v0.1.2（不动） | tag 已含全部提交 |

**L8**（2 仓）

| 仓 | 当前 tag | 目标版本 | 依据 |
|---|---|---|---|
| storage-lock-cli | v0.2.5 | v0.3.0 | 含 feat 提交 → 次版本 +1 |
| storage-lock-cloud-api | v0.2.5 | v0.3.0 | 含 feat 提交 → 次版本 +1 |
## 3. tag 顺序（严格按层串行；同层内可并行，但跨层必须等上一层 tag 全部推完且 proxy 可拉）

每一层内：**先 `git add <具体文件>` 定向提交剩余改动 → gofmt → 打 tag → push 分支与 tag → 等 1~2 分钟确认 `goproxy.cn` 能拉到该版本再做下一层**。

### L0
- `go-storage`：`v0.1.1` → 重打（5 个未发布提交）
- `go-utils`：`v0.1.0` → 重打（1 个未发布提交）

### L1
- `go-events`：`v0.1.0` → 保持（0 个未发布提交）

### L2
- `go-ntp-time-provider`：`v0.1.0` → 保持（0 个未发布提交）
- `go-storage-events`：`v0.1.0` → 保持（0 个未发布提交）
- `go-storage-lock-auditlog`：`v0.1.0` → 保持（0 个未发布提交）
- `go-storage-lock-otel`：`v0.1.0` → 重打（1 个未发布提交）
- `go-zap-logger-event-listener`：`v0.1.0` → 保持（0 个未发布提交）

### L3
- `go-storage-lock`：`v0.3.2` → 重打（8 个未发布提交）
- `go-storage-lock-prometheus`：`v0.2.1` → 重打（1 个未发布提交）

### L4
- `go-berkeleydb-storage`：`v0.2.0` → 重打（1 个未发布提交）
- `go-filesystem-storage`：`v0.1.0` → 重打（2 个未发布提交）
- `go-firebase-storage`：`v0.0.1` → 重打（2 个未发布提交）
- `go-hbase-storage`：`v0.1.0` → 重打（3 个未发布提交）
- `go-memory-storage`：`v0.1.0` → 重打（3 个未发布提交）
- `go-mongodb-storage`：`v0.1.2` → 保持（0 个未发布提交）
- `go-sql-based-storage`：`v0.1.1` → 保持（0 个未发布提交）
- `go-storage-lock-factory`：`v0.1.0` → 重打（1 个未发布提交）
- `go-storage-test-helper`：`v0.1.0` → 重打（3 个未发布提交）

### L5
- `go-access-storage`：`v0.1.1` → 保持（0 个未发布提交）
- `go-bos-storage`：`v0.1.0` → 重打（3 个未发布提交）
- `go-cassandra-storage`：`v0.1.0` → 重打（2 个未发布提交）
- `go-dameng-storage`：`v0.1.1` → 保持（0 个未发布提交）
- `go-db2-storage`：`v0.1.1` → 保持（0 个未发布提交）
- `go-dynamodb-storage`：`v0.1.0` → 重打（2 个未发布提交）
- `go-etcd-storage`：`v0.1.1` → 重打（3 个未发布提交）
- `go-firebird-storage`：`v0.1.1` → 保持（0 个未发布提交）
- `go-http-storage`：`v0.1.0` → 重打（2 个未发布提交）
- `go-kv-storage`：`v0.1.0` → 重打（2 个未发布提交）
- `go-ledisdb-storage`：`v0.1.0` → 重打（3 个未发布提交）
- `go-leveldb-storage`：`v0.1.0` → 重打（2 个未发布提交）
- `go-memcache-storage`：`v0.1.0` → 重打（3 个未发布提交）
- `go-memory-locks`：`v0.1.0` → 重打（2 个未发布提交）
- `go-mongodb-locks`：`v0.1.2` → 重打（1 个未发布提交）
- `go-mysql-storage`：`v0.1.1` → 保持（0 个未发布提交）
- `go-obs-storage`：`v0.1.0` → 重打（4 个未发布提交）
- `go-oceanbase-storage`：`v0.1.1` → 保持（0 个未发布提交）
- `go-oracle-storage`：`v0.1.1` → 保持（0 个未发布提交）
- `go-oss-storage`：`v0.1.0` → 重打（3 个未发布提交）
- `go-percona-storage`：`v0.1.1` → 保持（0 个未发布提交）
- `go-postgresql-storage`：`v0.1.2` → 保持（0 个未发布提交）
- `go-redis-storage`：`v0.1.0` → 重打（4 个未发布提交）
- `go-rocksdb-storage`：`v0.1.0` → 重打（2 个未发布提交）
- `go-s3-storage`：`v0.1.0` → 重打（4 个未发布提交）
- `go-snowflake-storage`：`v0.1.1` → 保持（0 个未发布提交）
- `go-sqlite3-storage`：`v0.2.1` → 保持（0 个未发布提交）
- `go-sqlserver-storage`：`v0.1.1` → 保持（0 个未发布提交）
- `go-storage-lock-coordination`：`v0.2.0` → 重打（5 个未发布提交）
- `go-sybase-storage`：`v0.1.1` → 保持（0 个未发布提交）
- `go-teradata-storage`：`v0.1.1` → 保持（0 个未发布提交）
- `go-zookeeper-storage`：`v0.1.0` → 重打（3 个未发布提交）
- `storage-lock-grpc-api`：`v0.2.0` → 重打（2 个未发布提交）

### L6
- `go-bos-locks`：`v0.1.2` → 保持（0 个未发布提交）
- `go-cassandra-locks`：`v0.1.2` → 保持（0 个未发布提交）
- `go-ceph-storage`：`v0.1.0` → 重打（3 个未发布提交）
- `go-dynamodb-locks`：`v0.1.2` → 保持（0 个未发布提交）
- `go-etcd-locks`：`v0.1.2` → 保持（0 个未发布提交）
- `go-event-listener-stdout`：`v0.1.0` → 保持（0 个未发布提交）
- `go-fastdfs-storage`：`v0.1.0` → 重打（3 个未发布提交）
- `go-glusterfs-storage`：`v0.1.0` → 重打（3 个未发布提交）
- `go-hdfs-storage`：`v0.1.0` → 重打（3 个未发布提交）
- `go-http-locks`：`v0.1.0` → 重打（2 个未发布提交）
- `go-juicefs-storage`：`v0.1.0` → 重打（3 个未发布提交）
- `go-kodo-storage`：`v0.1.0` → 重打（3 个未发布提交）
- `go-ks3-storage`：`v0.1.0` → 重打（3 个未发布提交）
- `go-kv-locks`：`v0.1.0` → 重打（2 个未发布提交）
- `go-leofs-storage`：`v0.1.0` → 重打（3 个未发布提交）
- `go-leveldb-locks`：`v0.1.1` → 保持（0 个未发布提交）
- `go-mariadb-storage`：`v0.1.1` → 保持（0 个未发布提交）
- `go-memcache-locks`：`v0.1.2` → 保持（0 个未发布提交）
- `go-minio-storage`：`v0.1.0` → 重打（3 个未发布提交）
- `go-moosefs-storage`：`v0.1.0` → 重打（3 个未发布提交）
- `go-mysql-locks`：`v0.1.2` → 保持（0 个未发布提交）
- `go-object-based-storage`：`v0.1.0` → 重打（3 个未发布提交）
- `go-obs-locks`：`v0.1.2` → 保持（0 个未发布提交）
- `go-oss-locks`：`v0.1.2` → 保持（0 个未发布提交）
- `go-postgresql-locks`：`v0.1.2` → 保持（0 个未发布提交）
- `go-qingcloud-object-storage`：`v0.1.0` → 重打（3 个未发布提交）
- `go-redis-locks`：`v0.1.1` → 保持（0 个未发布提交）
- `go-riak-s2-storage`：`v0.1.0` → 重打（3 个未发布提交）
- `go-s3-locks`：`v0.1.2` → 保持（0 个未发布提交）
- `go-sqldb-storage`：`v0.1.2` → 保持（0 个未发布提交）
- `go-sqlserver-locks`：`v0.1.2` → 保持（0 个未发布提交）
- `go-storage-lock-test`：`v0.1.1` → 重打（2 个未发布提交）
- `go-tidb-storage`：`v0.1.1` → 保持（0 个未发布提交）
- `go-us3-storage`：`v0.1.0` → 重打（2 个未发布提交）
- `go-uss-storage`：`v0.1.0` → 重打（3 个未发布提交）
- `go-zenko-storage`：`v0.1.0` → 重打（2 个未发布提交）
- `go-zookeeper-locks`：`v0.1.2` → 保持（0 个未发布提交）
- `storage-lock-http-api`：`v0.3.0` → 重打（6 个未发布提交）

### L7
- `go-beego-locks`：`v0.1.2` → 保持（0 个未发布提交）
- `go-gorm-locks`：`v0.1.2` → 保持（0 个未发布提交）
- `go-gorp-locks`：`v0.1.2` → 保持（0 个未发布提交）
- `go-mariadb-locks`：`v0.1.2` → 保持（0 个未发布提交）
- `go-remote-storage`：`v0.2.3` → 重打（2 个未发布提交）
- `go-sqldb-locks`：`v0.1.2` → 保持（0 个未发布提交）
- `go-sqlx-locks`：`v0.1.2` → 保持（0 个未发布提交）
- `go-storage-lock-example`：`v0.1.0` → 重打（3 个未发布提交）
- `go-tidb-locks`：`v0.1.2` → 保持（0 个未发布提交）
- `go-xorm-locks`：`v0.1.2` → 保持（0 个未发布提交）

### L8
- `storage-lock-cli`：`v0.2.5` → 重打（4 个未发布提交）
- `storage-lock-cloud-api`：`v0.2.5` → 重打（3 个未发布提交）

---

## 4. 执行步骤（可直接照抄）

### 4.1 发布前：修阻塞（这些是**代码/依赖**层面，不打 tag 无法绕过）

| # | 阻塞 | 证据（release-check 实跑） | 处置 |
|---|---|---|---|
| B1 | `go-storage-lock-coordination` 的 `AdoptPermit/AdoptRun` 未发版，`storage-lock-http-api` 与 `storage-lock-cloud-api` 在 `GOWORK=off` 下编译失败 | `--build-only` 的 FAIL 行：`admin/coordination.go:353:22: sem.AdoptPermit undefined`、`coordination.go:463:22: sem.AdoptPermit undefined` | 先发 coordination（L5）→ 回改两仓 go.mod 的 require 指向新 tag → 再发 L6/L8。**发布前必须重跑 release-check 确认两条 FAIL 消失** |
| B2 | ~~伪版本 `factory v0.0.2-0.20230830164658-…`（go-memory-locks、go-event-listener-stdout）~~ | **已修（2026-12-30）**：改为 `factory v0.1.0` + `GOWORK=off go mod tidy`，两仓 `go test` 通过，已推送 | — |
| B3 | ~~伪版本 `mysql-storage v0.0.3-0.20230912011331-…`（go-storage-lock-example）~~ | **已修（2026-12-30）**：改为 `mysql-storage v0.1.1`、`factory v0.1.0`、`sql-based-storage v0.1.1`；`GOWORK=off go build/vet/test` 通过 | — |
| B4 | ~~`go-memory-storage`、`go-storage-lock-factory` CHANGELOG 的 Unreleased 为空~~ | **已修（2026-12-30）**：按 git log 补条目，已推送 | — |
| B5 | 55 仓 tag 之后有新提交（见 §3） | `git rev-list tag..HEAD` | 按 §3 顺序重打 tag（**需用户授权**） |

> 当前实跑状态（2026-12-30 修复后）：
> - `--checks-only`：**PASS=306 FAIL=0**（干净 + CHANGELOG + 依赖已发布 三项全绿，5 秒）
> - `--build-only`：**PASS=406 FAIL=2**，仅剩 B1 的两条 `sem.AdoptPermit undefined`（约 8 分钟）
>
> 结论：B1 的前半（发 coordination 新 tag）是**对外发布**，需用户一句「可以发」；B5 全部 tag 同样需用户授权。除此之外没有任何代码/依赖层面的阻塞。

### 4.2 发布前自检（每次重跑，直到全绿）

```bash
cd /home/cc11001100/github/storage-lock
bash scripts/release-check.sh --checks-only   # 干净 / CHANGELOG / 依赖已发布；应 <10s
bash scripts/release-check.sh --build-only    # 加每仓 GOWORK=off 构建；约 8 分钟
bash scripts/release-check.sh --repos a,b,c   # 分批验收；发布前一小时用这个看单仓
```

判定：输出必须以 `汇总：PASS=N FAIL=0` 结尾，退出码 0。任何 FAIL 都不许发。

### 4.3 打 tag（按层）

单仓脚本（示例）：

```bash
cd /home/cc11001100/github/storage-lock/go-storage-lock-coordination
git tag -a v0.3.0 -m "v0.3.0: AdoptPermit/AdoptRun + 七原语跨后端语义测试"
git push origin main
git push origin v0.3.0
```

每层完成后等 1~2 分钟，用以下命令确认 proxy / 匿名拉取可用（**这一步决定下一层能不能开始**）：

```bash
GOWORK=off GOPROXY=https://goproxy.cn,direct go list -m -versions github.com/storage-lock/<repo>
```

### 4.4 全部 tag 后的收口

```bash
# 1) 每仓把兄弟依赖的 require 指向本次新 tag（只改本仓 go.mod/go.sum）
# 2) 重跑全量自检
bash scripts/release-check.sh --test-only
# 3) 生成发布说明与决策文档见 docs/RELEASE_DECISION.md（T6 交付）
```

---

## 5. 失败回滚预案

| 场景 | 检测点 | 回滚动作 |
|---|---|---|
| 某仓单测/构建失败 | `release-check.sh` 该仓 FAIL | 不发该仓 tag；其余层继续；修复后单独重发 |
| 打完 tag 发现内容不对 | 下游 `go get` 报错 / 语义测试回归 | `git tag -d vX.Y.Z` 只删本地；**远端 tag 删除属不可逆**：`git push origin :refs/tags/vX.Y.Z`，然后**不要复用同号**，发 `vX.Y.Z+1` 修订（Go module 若同号复用会污染 proxy 缓存与校验和） |
| 代理缓存了坏版本 | `go list -m -versions` 出现不该有的版本 | 到 `sum.golang.org` 与该版本不可撤回的事实之间做选择：**首选不复用、发新修订号**；必须下线时在 GitHub Release 里注明 yank 并联系 proxy（不要指望立刻生效） |
| 下游仓因 require 了坏版本而失败 | 下游 `GOWORK=off` 构建报 pseudo/版本不存在 | 下游 go.mod 回退到上一个好 tag，按 §4.3 重发下游 |
| L4 环（memory-storage ↔ test-helper）发一半失败 | 一侧已 tag、另一侧没 tag 导致 tidy 拿到旧版 | **同批**执行：两侧 tag 要么都不打要么都打；失败时立即 `git tag -d`，把两仓都回退 |

---

## 6. 实测记录（release-check 真实输出，2026-12-30）

```
$ bash scripts/release-check.sh --checks-only
release-check：模式=checks  Go=/home/cc11001100/.local/bin/go  仓数=102
汇总：PASS=306 FAIL=0 SKIP=0          # 耗时约 5s

$ bash scripts/release-check.sh --build-only
release-check：模式=build  Go=/home/cc11001100/.local/bin/go  仓数=102
汇总：PASS=406 FAIL=2 SKIP=0          # 耗时约 8 分钟
FAIL|storage-lock-cloud-api|build|coordination.go:463:22: sem.AdoptPermit undefined
FAIL|storage-lock-http-api|build|admin/coordination.go:353:22: sem.AdoptPermit undefined
```

三项前置检查的有效性由修复前的 FAIL 明细证明（同一脚本、同一天）：

| 检查 | 修复前抓到的例子 |
|---|---|
| clean | `FAIL|go-storage-lock|clean|?? docs/README.md ?? docs/ops/ …`（未提交文档） |
| changelog | `FAIL|go-memory-storage|changelog|v0.1.0 之后有 3 个提交但 Unreleased 为空`；factory 同 |
| deps | `FAIL|go-memory-locks|deps|factory@v0.0.2-0.20230830164658-…（实际 tag: v0.1.0）`；event-listener-stdout、example 同 |
| build | `FAIL|storage-lock-http-api|build|…AdoptPermit undefined`（即 B1，截至本日仍未解） |

## 7. 已知限制与不做的事

- **release-check 不做任何写操作**：不 tidy、不 tag、不 push。
- `--test-only` 需要真实介质（etcd/redis/mongo/mysql…）；缺服务时对应仓会 FAIL，属预期。发布判定用 `--build-only` 严格全绿 + 有服务时的 `--repos` 分批 `--test-only` 抽测。
- 5 个非 Go 仓（java-storage-lock / python-storage-lock / go-storage-lock-skills / storage-lock.github.io / storage-lock-ui）独立节奏：前三个至今**无 tag、无 CI**（T4 补）；后两个是站点/静态页，不进 Go 发布顺序。
- 跨语言仓不参与 §3 tag 顺序；它们只消费 Go 仓的 HTTP/gRPC 契约。
