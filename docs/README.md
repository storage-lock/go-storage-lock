# 本仓文档索引

本目录只放索引；具体文档按类别放在子目录（`ops/` 运维与发布、`superpowers/plans/` 历史计划）。

| 文档 | 类别 | 说明 |
|---|---|---|
| [2026-12-30-RELEASE_DECISION.md](ops/2026-12-30-RELEASE_DECISION.md) | ops | **发布决策**：A/B/C 分级与证据链、go/no-go 清单、发布步骤（与 release-check 逐条对应）、判定当时唯一硬阻塞 B1（已于 2026-12-30 解除）、已知限制、**明确拒绝的能力及理由** |
| [2026-12-30-RELEASE_PLAN.md](ops/2026-12-30-RELEASE_PLAN.md) | ops | 全生态发布计划：102 Go 仓分层与 tag 顺序、当前→目标版本、发布前自检、回滚预案 |
| [2026-12-30-RELEASE_RECORD.md](ops/2026-12-30-RELEASE_RECORD.md) | ops | **发布记录**：本轮实际发布的 95 仓新旧版本对照、L0→L8 分层执行结果、goproxy 可拉验证、全量检查与构建结论、回滚预案 |
| [2026-12-30-NEXT_RELEASE_PLAN.md](ops/2026-12-30-NEXT_RELEASE_PLAN.md) | ops | **下个版本迭代计划**：发布后差距审核，P0×3（run-all 未跑真实后端 / coordination GOWORK=off 编译失败 / 队列 payload 丢失）/ P1×4（34 介质未跑语义、CI 无 schedule、57 仓版本滞后、HealthCheckable 零实现）/ P2×6，每条含证据、验收标准与改动仓。**P1-2/P1-3/P1-4/P2-3/P2-5 已于 2026-12-30~2027-01-01 完成**，落地记录见各节 |
| [2027-01-01-RELEASE_RECORD.md](ops/2027-01-01-RELEASE_RECORD.md) | ops | **发布记录（第二轮迭代）**：89 仓新 tag（含 3 个纯文档补发 tag）、L0→L6 分层执行、16 个后端真实探活落地、nil 接收者 SIGSEGV 与 ZooKeeper 就绪判据两个真实缺陷修复、发布前 `--test-only` PASS=510 FAIL=0 与发布后 checks/build 全绿 |
| [2027-01-02-healthcheckable-audit.md](ops/2027-01-02-healthcheckable-audit.md) | ops | **T4**：HealthCheckable 实测口径校正（0/16/25 三个数字并存的原因），真实为 25 仓可用（11 直接实现 + SQL 基类继承 13 + 基类自身），新增 `go-storage-lock-test/backends/health_contract_test.go` 锁住名单 |
| [2027-01-02-tombstone-extra-waiters.md](ops/2027-01-02-tombstone-extra-waiters.md) | ops | **T1**：释放/回滚墓碑丢失排队登记与 Extra 元数据；复现用例、`buildReleaseTombstone` 统一构造、版本语义说明 |
| [2027-01-02-renew-bounded-inspect-deepcopy.md](ops/2027-01-02-renew-bounded-inspect-deepcopy.md) | ops | **T2**：Renew 版本冲突重试加 30 次上限并优先暴露 `ErrLockLost`；Inspect 改深拷贝快照；含测试可证伪性说明 |
| [2027-01-02-sweep-degrade.md](ops/2027-01-02-sweep-degrade.md) | ops | **T3**：墓碑清理按 `CapabilityAtomicDelete` 分流，对象存储族降级为 CAS 改写墓碑（消除 TOCTOU 误删）；cloud-api 默认监听改回环 |
| [2027-01-02-RELEASE_RECORD.md](ops/2027-01-02-RELEASE_RECORD.md) | ops | **发布记录（第三轮迭代首发）**：`go-storage-lock` v0.4.5 / `go-storage` v0.2.3 / `storage-lock-cloud-api` v0.3.3 / `storage-lock-cli` v0.3.2；为什么必须发版（CLI 在 GOWORK=off 下走缓存版本）、四个修复的用户可见后果、遗留风险 |
| [2027-01-02-RELEASE_RECORD-round4.md](ops/2027-01-02-RELEASE_RECORD-round4.md) | ops | **发布记录（第四轮迭代 T1–T6）**：`go-remote-storage` v0.2.7 / `go-storage-lock-coordination` v0.3.3 / `storage-lock-http-api` v0.4.4 / `storage-lock-cli` v0.3.3；自底向上发版顺序、rev-list tag..HEAD=0、代理可见性与 Release 产物核验、回滚预案 |
| [2026-05-27-fix-three-critical-bugs.md](superpowers/plans/2026-05-27-fix-three-critical-bugs.md) | plans | 历史计划：三个高危缺陷修复（归档参考） |
