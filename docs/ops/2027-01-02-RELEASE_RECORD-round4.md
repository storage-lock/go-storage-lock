# 发布记录：2027-01-02 第四轮迭代 T1–T6（4 仓）

- 日期：2027-01-02
- 状态：**已发布**（4 个 tag 全部推远端，代理已可见，CLI 二进制 7 个资产已上传）
- 上一轮记录：[2027-01-02-RELEASE_RECORD.md](2027-01-02-RELEASE_RECORD.md)
- 本轮目标来源：vibe-goal `2027010210bugtoctoucli-6b3803` 的 T1–T5
- 授权：用户 2027-01-02 指令「你自己规划继续迭代 10 个版本，继续审查我们的分布式锁的 BUG
  并且修复，以及寻找看下能够为用户提供的更多的更真实的价值」

## 为什么要发这一轮

T1 修的是**对象存储族会误删活记录**（TOCTOU），T2 修的是**同一 slot 出现两个持有者**
（可过期许可不续租），这两个缺陷只有在**已发布版本里被修掉**才会到用户手上——四个仓都
用 `GOWORK=off` 验证，依赖的是缓存中的已发布版本，不发版等于用户一行代码都拿不到。

## 1. 本轮发布了什么

| 仓 | tag | tag..HEAD | 内容性质 |
|---|---|---|---|
| go-remote-storage | `v0.2.7` | 0 | 修复：清理/删除路径按 `CapabilityAtomicDelete` 分流（TOCTOU）；新增：两级入站限流 + `list_truncated_total` 真实采集 |
| go-storage-lock-coordination | `v0.3.3` | 0 | 修复：可过期许可续租、CAS 重试尊重 ctx 并退避、版本耗尽不回绕 |
| storage-lock-http-api | `v0.4.4` | 0 | 新增：跨语言契约 A1–A9 + Java 客户端纳入 `javac`；依赖升 coordination v0.3.3；`docs/README.md` 索引 |
| storage-lock-cli | `v0.3.3` | 0 | 新增：`skills --dry-run`（15 组 20 个破坏性子命令）、`--output=table`、`skills proto`、`skills doctor`；依赖升 remote-storage v0.2.7 / coordination v0.3.3 |

`go-storage-lock` 本轮无改动（仍是 `v0.4.5`，tag..HEAD = 0）。

## 2. 发布顺序与依赖约束

四个仓**都没有本地 `replace`**，只依赖已发布版本，所以必须自底向上、每层「tag → 等代理
可见 → 上层 `go get` 升级 → 再 tag」：

1. `go-remote-storage v0.2.7`（无下游依赖痛点）
2. `go-storage-lock-coordination v0.3.3`（上游 remote-storage 不参与其依赖）
3. `storage-lock-http-api v0.4.4`（依赖 coordination v0.3.1 → v0.3.3）
4. `storage-lock-cli v0.3.3`（依赖 remote-storage v0.2.2 → v0.2.7、coordination v0.3.0 → v0.3.3）

## 3. 核验结果（逐条可复核）

### 3.1 rev-list tag..HEAD 为 0

四个仓分别执行 `git rev-list --count $(git describe --tags --abbrev=0)..HEAD`，输出均为 `0`，
`git status --porcelain` 均为空：

| 仓 | tag | tag..HEAD | 工作区 |
|---|---|---|---|
| go-remote-storage | v0.2.7 | 0 | clean |
| go-storage-lock-coordination | v0.3.3 | 0 | clean |
| storage-lock-http-api | v0.4.4 | 0 | clean |
| storage-lock-cli | v0.3.3 | 0 | clean |

### 3.2 代理可见性

在每个 tag 推送到远端后，用全新临时模块（`go mod init probe`，`GOWORK=off`，
`GOPROXY=https://proxy.golang.org,direct`）执行 `go list -m -versions`，输出末位版本即新 tag：

```
go-remote-storage: v0.2.7
go-storage-lock-coordination: v0.3.3
storage-lock-http-api: v0.4.4
```

CLI 的二进制由 goreleaser 按 tag 发布，不走 Go 模块版本回读（`go install` 场景同样可用）。

### 3.3 测试

四个仓在打 tag 前都用 `GOWORK=off go test -count=1 ./...` 跑过全量：

- go-remote-storage：7 个包全 `ok`（含 `Test` 56s 的 client 集成套件）
- go-storage-lock-coordination：`ok ... 47.337s`
- storage-lock-http-api：`ok .../admin 6.479s`
- storage-lock-cli：`ok .../cmd 0.161s`、`pkg/creater`、`pkg/manager`

### 3.4 Release 产物

`gh run list --repo storage-lock/storage-lock-cli` 显示 tag `v0.3.3` 触发的 `Go package`
与 `Release` 两个 workflow 均 `completed success`；`gh release view v0.3.3` 返回
`tagName=v0.3.3 assets=7`（Linux/macOS/Windows × amd64/arm64 + checksums）。

`storage-lock-http-api` 与另两个库仓没有 release workflow，只有 `golang.yaml` CI，无 Release 资产，
这是既有设计（库仓由 Go module proxy 分发）。

## 4. 回滚预案

任一 tag 发现严重回归：`git tag -d <tag> && git push origin :refs/tags/<tag>`（代理上已缓存的
版本不可撤回，只能发下一个补丁版本并在 CHANGELOG 里点名作废版本）。CLI 若二进制不可用，
下游可临时锁回 `v0.3.2`。

## 5. 遗留

- `java-storage-lock` / `python-storage-lock` 本轮无改动，也未打 tag（无版本常量文件 /
  `0.1.0-SNAPSHOT`），跨语言契约由 http-api 的 A1–A9 守住。
- `storage-lock-http-api` 的 `v0.4.4` 不含 Release 二进制，部署方仍从源码构建。
