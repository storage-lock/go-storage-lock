# 清理路径：不支持条件删除时降级为 CAS 墓碑（T3）

> 2027-01-02 · 类别 ops · 关联任务 T3 · 影响仓 `go-storage-lock`、`go-storage`、`storage-lock-cloud-api`

## 结论

`SupportsAtomicDelete` / `CapabilityAtomicDelete` 此前是**没有任何消费方的能力位**：
所有存储实现都在声明与否上分了两派，但代码里没有一处按它分流。真正的缺陷不在于
「能力位没人读」，而在于 **清理路径用了不该用的删除方式**。

对象存储族的 `DeleteWithVersion`（`go-s3-storage/s3_storage.go:250`、
`go-bos-storage/bos_storage.go:195`、`go-oss-storage/oss_storage.go:195`）实现是
「读 - 比对版本 - 无条件删除」，读与删之间存在 TOCTOU 窗口。清理僵尸锁时如果
恰好在窗口里有人重新持有这把锁，**新记录会被一起删掉**——这正是条件删除能力位
要防的事，而清理路径当时对此毫无区分。

## 修复

### 清理降级（`sweep.go`）

新增 `sweepDelete(ctx, s, info) (deleted bool, err error)`（`:234`）：

- 声明了 `CapabilityAtomicDelete` 的后端：走 `DeleteWithVersion`，物理删除；
- 未声明的后端：**不再直删**，改为 `UpdateWithVersion` 做 CAS 改写——
  `LockCount=0`、`OwnerId=""`、版本 +1，并在 `Extra` 打上清理标记
  `storage-lock-sweep-cleaned=<保留期水位 RFC3339Nano>`（`:257`、`:263`）。

判定循环同步加了一条 `info.Extra[sweepCleanedMarkerKey] == ""`（`:181`），
已打过标记的记录下一轮直接跳过，不会每轮重复改写。`SweepResult` 新增
`MarkedForCleanup` 计数（`:87-91`），与物理删除的 `Swept` 分开统计，让运维能看出
当前后端是哪种清理模式。

降级路径保留了 fencing token 单调性：版本照常递增，只是记录留存在存储里变墓碑，
而不是消失。

### 能力位注释与实现对齐（`go-storage/capability.go`）

`SupportsAtomicDelete` 补全语义契约：声明该能力意味着 `DeleteWithVersion` 必须
「版本不匹配时一条都不改」，并明确写出真实消费方是 `go-storage-lock` 的清理路径，
以及为什么它不在 `MustCapabilities` 里（释放路径始终写墓碑、从不直删，互斥性不依赖它）。

### cloud-api 默认监听回环（`storage-lock-cloud-api`）

同一轮里顺手收掉一个部署事故级默认值：`main.go` 原先默认 `:8080`（全网卡监听），
而这个服务的全部鉴权只有租户 HMAC key。现改为常量 `defaultListenAddr = "127.0.0.1:8080"`，
`--addr` / `STORAGE_LOCK_ADDR` 仍可显式覆盖；`deploy/Dockerfile` 的
`ENV STORAGE_LOCK_ADDR` 同步为回环，README 新增「监听地址」一节说明两种对外方式。

启动日志增加 `loopback_only` 字段，实际生效范围可直接核对；非回环且未配 TLS 时
额外 warn 一条明文暴露警告。

## 验证

- `sweep_degrade_test.go`：`noConditionalDeleteStorage`（覆写 `Capabilities()` 剔除
  `CapabilityAtomicDelete`）下，`TestSweepDegradesToCassWhenAtomicDeleteUnsupported`
  断言 `Swept=0`、`MarkedForCleanup=1`、版本 7→8、`Extra` 业务键保留、清理标记存在、
  第二轮 `Eligible=0`、仍被持有的记录不动。
- `go test -run TestSweep .` → `ok 0.056s`。
- `main_addr_test.go`：`TestDefaultListenAddrIsLoopback` + `TestIsLoopbackListen`
  （`:8080`、`0.0.0.0:8080`、`[::]:8080` 均判非回环；`127.0.0.2`、`localhost`、`[::1]` 判回环）。
- `go test -count=1 ./storage-lock-cloud-api/... ./go-storage-lock/...` 见 T3 证据。

## 遗留

降级模式下的墓碑不会自己消失，会一直占用一条存储记录（每把锁一条，非每操作一条）。
后续可考虑给清理标记加一个「N 轮后可再认领」的收敛策略，或按后端提供显式
`PurgeTombstones` 运维入口。
