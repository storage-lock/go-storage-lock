# 发布记录：2027-01-02 第三轮迭代首发（4 仓）

- 日期：2027-01-02
- 状态：**已发布**
- 上一轮记录：[2027-01-01-RELEASE_RECORD.md](2027-01-01-RELEASE_RECORD.md)
- 本轮目标来源：vibe-goal `2027010110bugextrarenewa-6b37d0` 的 T1–T5（第三轮迭代前 5 个任务）
- 授权：用户 2027-01-01 指令「你自己规划继续迭代 10 个版本，继续审查我们的分布式锁的 BUG 并且修复，以及寻找看下能够为用户提供的更多的更真实的价值」

## 为什么要发这一轮（不是例行发版）

第三轮前 5 个任务的修复**全部在核心仓里**，而 CLI 在 `GOWORK=off`（即普通用户 `go install`
的场景）下加载的是**缓存中的已发布版本**（`go-storage-lock@v0.3.8` / `go-storage@v0.2.0` /
`go-sqlite3-storage@v0.2.0`）。也就是说：本地代码改好了、测试绿了，**只要不发版，用户一行
代码都拿不到**。最直接的证据是 T3 的清理降级——本地 `sweep` 走的是 `MarkedForCleanup`
分支，而 CLI 用缓存版本跑同一条命令仍然报 `swept:2`。

## 1. 本轮发布了什么

| 仓 | tag | tag..HEAD | 内容性质 |
|---|---|---|---|
| `go-storage-lock` | `v0.4.5` | 5 提交 → 0 | 三个高危缺陷修复（墓碑丢元数据 / Renew 无限重试 / Inspect 浅拷贝）+ 清理路径按能力分流 + 文档 |
| `go-storage` | `v0.2.3` | 1 提交 → 0 | 仅 `capability.go` 注释：`SupportsAtomicDelete` 语义契约与真实消费方 |
| `storage-lock-cloud-api` | `v0.3.3` | 1 提交 → 0 | 默认监听地址从通配改为 `127.0.0.1:8080` |
| `storage-lock-cli` | `v0.3.2` | 2 提交 → 0 | 新增 `skills doctor` 只读锁体检命令 + skills 子模块 + `go.mod` 升到 go-storage v0.2.3 / go-storage-lock v0.4.5 |

## 2. 三个真实缺陷（都是「默认用法就会中招」的那种）

### 2.1 墓碑释放丢弃排队登记与 `Extra`（`go-storage-lock`）

`lockRollback` 与 `runlockRelease` 各自拼装墓碑，都只拷了「属于自己」的字段：

- `lockRollback`（看门狗启动失败回滚）丢掉 `Waiters` / `WriteIntentOwner` /
  `WriteIntentSince` / `Extra`；
- `runlockRelease`（读锁释放）丢掉 `Extra`。

后果不是「少个字段」这么轻：**别人的排队登记被静默抹掉**，公平队列里排了半天的等待者
凭空消失；`Extra` 里的业务元数据（含 T3 的清理水位标记）一起蒸发。修复方式是收敛到
`buildReleaseTombstone` 一处拼装，保留 `Waiters`、写意图与 `Extra`（深拷贝），只清
`ReadOwners`。回归用例在修复前是红的。

### 2.2 `Renew` 版本冲突无限重试（`go-storage-lock`）

持续 `ErrVersionMiss` 时没有重试上限，只能靠调用方 `ctx` 超时兜底——等于把「锁在自己
名下但版本一直被抢」这种病理性竞争变成了无限循环。现在重试 30 次后返回带上下文的
`ErrVersionMiss`；每轮检查 held-lost 信号，持有权已丢失时直接 `ErrLockLost`，不再为不
属于自己的锁续租。

同一提交还修了 `Inspect`：返回的 `LockStatus.Information` 直接浅拷贝结构体，
`ReadOwners` / `Extra` 与内部记录共享底层 map，调用方改写快照会污染后续读取。改为
`cloneLockInformation` 深拷贝。

### 2.3 清理路径用了会误删的删除方式（`go-storage-lock` + `go-storage`）

`CapabilityAtomicDelete` 此前是**零消费方**的能力位。真正的缺陷在清理路径：
S3/OSS/BOS 的 `DeleteWithVersion` 实现是「读—比对版本—无条件删除」，读与删之间有
TOCTOU 窗口。清理僵尸锁时若恰好有人在窗口里重新持有这把锁，**新记录会被一起删掉**。

现在 `sweepDelete` 按能力分流：声明了 `CapabilityAtomicDelete` 的后端物理删除；未声明的
降级为 `UpdateWithVersion` 改写墓碑（`LockCount=0`、版本 +1、`Extra` 打
`storage-lock-sweep-cleaned` 水位标记），下一轮按标记跳过。`SweepResult` 新增
`MarkedForCleanup` 与 `Swept` 分开统计。降级不破坏 fencing token 单调性——版本照常递增。

### 2.4 cloud-api 默认全网卡监听（`storage-lock-cloud-api`）

缺省 `--addr` 是通配地址，进程一启动就把锁库摊给整个网络：同网段任何人都能
`ListLocks` 看到全部 owner 与 `Extra`、能释放别人的锁。改为缺省 `127.0.0.1:8080`，
显式 `--addr`/`STORAGE_LOCK_ADDR` 仍可覆盖，启动日志区分回环/非回环。

## 3. 用户价值：`skills doctor`

`observe` 回答"有什么锁"，`sweep` 负责清理，中间缺一个"判断是否有问题"的环节。`v0.3.2`
的 `skills doctor` 用一次 `ListLocks` + 一次 `GetTime`（零写入）产出六个稳定结论码：
`stale_holder`（error）、`lease_starved`、`long_waiter`、`stuck_write_intent`、
`orphan_marker`、`storage_capability`（error）。每条结论带 `code` + 严重度，顶层 `healthy`
恒在且只在出现 error 时为 false，空库明确输出 `nothing_to_check`。

## 4. 验证

- `go-storage-lock`：`GOWORK=off go test -count=1 ./...` 全绿；T1/T2 的 validate 各连续
  通过 3/3 轮，T3 4/3 轮。
- 每个仓发版前 `rev-list --count <tag>..HEAD` 为 0（见 §1 表格第三列）。
- 代理可见性核验见 §6。

## 5. 遗留

- 对象存储族（S3/OSS/BOS/US3/COS…）的 `DeleteWithVersion` 本身仍是「读-删」两步语义；
  本轮只保证**清理路径**不再依赖它，后端实现层面的 TOCTOU 窗口仍存在。要彻底解决需要
  后端改用条件删除 API（S3 需 `If-Match` + ETag 支持），记入后续迭代。
- `MarkedForCleanup` 是新增字段，下游若对 `SweepResult` 做全字段 JSON 断言会看到多出来的
  key；这是新增而非改名的向后兼容变化。

## 6. 代理可见性核验

新 tag 推送后，在**空的模块缓存**（`GOPATH=/tmp/proxycheck2/gopath`）下从 `goproxy.cn`
拉取，四个版本全部解析成功，没有沿用本地缓存：

```
$ GOPROXY=https://goproxy.cn,direct GOSUMDB=off GOWORK=off go list -m <module>@<version>
github.com/storage-lock/go-storage-lock@v0.4.5        -> go-storage-lock v0.4.5
github.com/storage-lock/go-storage@v0.2.3             -> go-storage v0.2.3
github.com/storage-lock/storage-lock-cloud-api@v0.3.3 -> storage-lock-cloud-api v0.3.3
github.com/storage-lock/storage-lock-cli@v0.3.2       -> storage-lock-cli v0.3.2
```

本轮没有出现上一轮记录的「补发 tag 在公共代理上 404」现象。

## 7. 发版真正兑现了什么（端到端实证）

发版前 CLI 在 `GOWORK=off` 下仍走 `go-storage-lock@v0.3.8`，`skills sweep --stale=1s`
对一条 SQLite 僵尸记录直接物理删除（`observe` 随后为 0 条）。把 CLI 升到
`go-storage-lock@v0.4.5` 后，同样的僵尸记录：

```
$ storage-lock-cli skills sweep --stale=1s --retention=0s
{"status":"swept","message":"0 record(s) deleted; 1 zombie(s) matched","stale":1,"eligible":1,"ids":["s1"]}

$ storage-lock-cli skills observe
{"total":1,"locks":[{"lock_id":"s1","version":2,"lock_count":0,"status":"free",
 "meta":["storage-lock-sweep-cleaned=2027-01-01T18:12:47Z"]}]}

$ storage-lock-cli skills doctor
{"status":"healthy","healthy":true,"findings":[{"code":"orphan_marker","severity":"info",
 "lock_id":"s1","detail":"墓碑已在 2027-01-01T18:12:47Z 被标记清理，记录仍在：等待下一轮 sweep 或确认保留期"}]}
```

`version` 从 1 涨到 2（fencing token 单调）、`lock_count` 归零、`meta` 带上清理水位，
`sweep` 不再误删活记录——这就是「不发版用户拿不到」的直接反证。

