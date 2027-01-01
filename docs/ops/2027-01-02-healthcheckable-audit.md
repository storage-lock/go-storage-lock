# 文档口径校正：HealthCheckable 实测与能力矩阵同步（T4）

> 2027-01-02 · 类别 ops · 关联任务 T4 · 影响仓 `go-storage-lock`（文档）、`go-storage-lock-test`（契约测试）

## 结论

两份文档对 `HealthCheckable` 的结论都已失真：

- `DISTRIBUTED_LOCK_GAP_ANALYSIS.md` 写「**没有一个存储实现它**」；
- `CURRENT_CAPABILITIES.md` 写「16 个后端」。

逐仓 grep 实测后，真实情况是 **25 个仓可以通过 `/health` 的
`storage.HealthCheckable` 类型断言**：

| 层级 | 数量 | 仓 |
|---|---|---|
| 直接定义 `Health(ctx) error` | 11 | cassandra、etcd、filesystem、leveldb、mariadb、memory、mongodb、redis、sqlite3、tidb、zookeeper |
| SQL 基类提供、被嵌入继承 | 13 + 1 基类 | sql-based（基类自身）+ access、dameng、db2、firebird、mysql、oceanbase、oracle、percona、postgresql、snowflake、sqlserver、sybase、teradata |

`mariadb` 自己直接定义了 `Health`（内嵌 `*MysqlStorage`），所以同时出现在两列的语境里但只计一次；
`tidb` 同理由自己定义。

## 为什么之前的数字对不上

前一轮计数按「仓里有没有 `var _ storage.HealthCheckable` 编译期断言」去数，只数到 6 个；
按「有没有 `Health(ctx)` 方法定义」去数，又不算继承。两个口径都不一样，于是 0 / 16 / 25 三个数字在不同文档里并存。

这次的判定口径固定为**运行期接口断言**——也就是 `/health` 真正用的那一步：

```go
if _, ok := store.(storage.HealthCheckable); ok { ... }
```

只有这个口径才和运维行为一致。

## 落地：契约测试

新增 `go-storage-lock-test/backends/health_contract_test.go`（同模块，依赖已齐）：

- `TestDirectImplementations`：11 个直接实现者的零值指针逐个断言
  `storage.HealthCheckable` + `storage.Storage`；
- `TestSQLBaseClassContract`：SQL 基类 + 13 个继承仓一起断言。

放在 `go-storage-lock-test/backends` 而不是核心库，是因为核心库的 `GOWORK=off`
模式下不该依赖 24 个存储实现；`backends` 子模块本来就是「所有实现编译进来」的地方。

```console
$ go test -count=1 -run 'TestDirectImplementations|TestSQLBaseClassContract' -v .
=== RUN   TestDirectImplementations
--- PASS: TestDirectImplementations (0.00s)
=== RUN   TestSQLBaseClassContract
--- PASS: TestSQLBaseClassContract (0.00s)
PASS
ok  	github.com/storage-lock/go-storage-lock-test/backends	0.016s
```

## 同步的文档

- `DISTRIBUTED_LOCK_GAP_ANALYSIS.md`：删掉「无实现 / Cloud 默认监听 `:8080` / AtomicDelete 无消费方」
  三条过期结论（后两条已于 T3 关闭），表中 HealthCheckable 行改为实测名单；
- `CURRENT_CAPABILITIES.md`：16 → 25，写明两层结构与契约测试位置；
- `DISTRIBUTED_LOCK_GAP_ANALYSIS.md` 表格里 `CapabilityAtomicDelete` 一行同步为「已实现」并指向 `sweep.go:234`。

## 遗留

`go-firebird-storage` 曾经有一处「多余空 `Init`」的回归（记忆里修过），本轮的契约测试只覆盖方法集，
不覆盖运行期行为；真实探活仍由 `go-storage-lock-test` 的 docker 套件按需验证。
