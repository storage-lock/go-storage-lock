package storage_lock

// 僵尸锁清理（retention sweep）。
//
// 为什么需要：释放锁不是物理删除——删除会让 fencing token 回到 1 并产生 ABA，
// 所以释放走"墓碑"（LockCount=0、版本 +1）。代价是记录只增不减。
// 另外，持有者崩溃或被抢占后再没人来释放时，记录会一直标记为"持有"，
// 永久占着存储，任何默认的后台清理都不会碰它。
//
// 清理规则刻意保守，宁可少删也不能误删一条可能正在被持有的记录：
//
//  1. Sweep（默认）：只删除"已释放且最后一次变更早于保留期"的墓碑。
//     持有中的记录（LockCount>0）一律跳过，哪怕租约早已过期——
//     误删一条正在被持有的记录会让 fencing token 回退，是真正的事故。
//
//  2. SweepStale（显式）：在默认规则之外，额外清理"仍然标记为持有、
//     但租约过期时间早于 now-staleAfter"的僵尸记录。这是运维手动动作：
//     清理器与锁算法共用同一个时间源，理论上一致，但一旦时钟被校正
//     （NTP 回拨/主机搬迁），就可能把一条刚被续租的记录误判成僵尸，
//     所以它不能挂到自动后台任务上。
//
// 3. 时间基准一律用 Storage.GetTime（或调用方注入的 TimeProvider），
//     绝不用本机时钟——多机之间时钟偏移会让"是否过期"的判断不一致。
//
// 4. 删除走 DeleteWithVersion 条件删除而不是无条件 DELETE：遍历期间这把锁
//     可能刚好被别人重新持有（版本变了），条件删除会让它失败并在结果里
//     计为 Failed，下一轮再判断——这正是我们要的保护。

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/storage-lock/go-storage"
)

// 默认值。与 go-remote-storage 服务端保持一致，便于跨服务端统一运维口径。
const (
	// DefaultSweepRetention 墓碑记录的默认保留期。
	DefaultSweepRetention = 30 * 24 * time.Hour
	// DefaultSweepBatchSize 一轮默认最多删除多少条。
	DefaultSweepBatchSize = 500
)

// SweepOptions 是清理的配置。零值可用。
type SweepOptions struct {
	// Retention 墓碑记录（已释放）的保留时长，从"最后一次变更"算起。
	// 0 表示使用 DefaultSweepRetention；负数表示不清理墓碑（只做僵尸清理或只统计）。
	Retention time.Duration
	// BatchSize 一轮最多删除多少条。0 表示使用 DefaultSweepBatchSize。
	// 负数表示不限（运维一次性清理时用，但普通后台任务不应这么做）。
	BatchSize int
	// Prefix 非空时只处理 lock id 以该前缀开头的记录。
	//
	// 多租户共用一个存储时（每个租户在自己的 namespace 前缀下），
	// 后台清理必须只扫自己的前缀，否则一个实例会删掉别的租户的墓碑——
	// 虽然墓碑迟早都要删，但让 A 租户的运维动作影响 B 租户的数据是不可接受的。
	Prefix string
	// DryRun 为真时只统计符合条件记录，不执行任何删除。
	// 运维先看"会删多少、删哪些"再决定要不要真删，是最安全的顺序。
	DryRun bool
	// Now 可选，覆盖时间源。默认用 Storage.GetTime。
	// 测试或调用方已有可靠时间源时注入；注入后必须与锁算法使用同一时间源。
	Now func(ctx context.Context) (time.Time, error)
}

// SweepResult 是一轮清理的结果。
type SweepResult struct {
	// Swept 实际删除的记录数（DryRun 时恒为 0）。
	Swept int
	// Eligible 符合删除条件的记录数，含因批次上限未删的。
	Eligible int
	// SkippedHeld 因为仍被持有（LockCount>0）而跳过的记录数。
	SkippedHeld int
	// Failed 删除失败次数。通常是并发重新持有导致的版本竞争
	// （ErrVersionMiss / ErrLockNotFound），下一轮会再判断，不是故障。
	Failed int
	// Truncated 本轮达到 BatchSize 上限，说明还有积压，下一轮继续。
	Truncated bool
	// Stale 本轮按僵尸规则（SweepStale）判定符合条件的记录数（含已删与未删）。
	Stale int
	// IDs 本轮删除（或 DryRun 时"将要删除"）的 lock id，按遍历顺序。
	// 供运维核对"删的正好是我以为的那些"，也便于写日志。
	IDs []string
	// Duration 本轮耗时。
	Duration time.Duration
}

// Empty 报告本轮是否什么都没发生，便于调用方决定是否打日志。
func (r SweepResult) Empty() bool {
	return r.Eligible == 0 && r.SkippedHeld == 0
}

// Sweep 按默认保守规则清理：只删已释放且超过保留期的墓碑，绝不碰仍持有中的记录。
func Sweep(ctx context.Context, storage storage.Storage, opts SweepOptions) (SweepResult, error) {
	return sweep(ctx, storage, opts, 0, false)
}

// SweepStale 在默认规则之外，额外清理"仍标记为持有但租约过期超过 staleAfter"的僵尸。
//
// staleAfter 必须是正数。语义：一条记录的 LeaseExpireTime 早于 now-staleAfter 时
// 视为持有者已不可能再来续租，可以安全删除。
//
// 这是运维手动动作，不要挂到周期后台任务上（理由见文件头注释）。
func SweepStale(ctx context.Context, storage storage.Storage, opts SweepOptions, staleAfter time.Duration) (SweepResult, error) {
	if staleAfter <= 0 {
		return SweepResult{}, errors.New("storage-lock: SweepStale requires a positive staleAfter")
	}
	return sweep(ctx, storage, opts, staleAfter, true)
}

func sweep(ctx context.Context, storage storage.Storage, opts SweepOptions, staleAfter time.Duration, includeStale bool) (SweepResult, error) {
	start := time.Now()
	var res SweepResult

	if storage == nil {
		return res, ErrStorageNil
	}
	retention := opts.Retention
	if retention == 0 {
		retention = DefaultSweepRetention
	}
	batch := opts.BatchSize
	if batch == 0 {
		batch = DefaultSweepBatchSize
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = storage.GetTime
	}

	now, err := nowFn(ctx)
	if err != nil {
		return res, fmt.Errorf("storage-lock: sweep get time: %w", err)
	}

	// retention < 0 表示不清理墓碑，只做僵尸清理/统计。
	var tombstoneDeadline time.Time
	filterTombstones := retention >= 0
	if filterTombstones {
		tombstoneDeadline = now.Add(-retention)
	}
	staleDeadline := now.Add(-staleAfter)

	iter, err := storage.List(ctx)
	if err != nil {
		return res, fmt.Errorf("storage-lock: sweep list: %w", err)
	}

	for iter.Next() {
		info := iter.Value()
		if info == nil || info.LockId == "" {
			continue
		}
		if opts.Prefix != "" && !strings.HasPrefix(info.LockId, opts.Prefix) {
			continue
		}

		eligible := false
		if info.LockCount > 0 {
			// 仍标记为持有：默认绝不删；只有显式 SweepStale 且租约过期足够久才删。
			// 零值租约过期时间说明记录缺少字段，不能推断出"已过期"。
			if includeStale && !info.LeaseExpireTime.IsZero() && info.LeaseExpireTime.Before(staleDeadline) {
				eligible = true
				res.Stale++
			} else {
				res.SkippedHeld++
			}
		} else if filterTombstones {
			// 已释放的墓碑：最后一次变更早于保留期才删。
			lastChange := tombstoneLastChange(info)
			if !lastChange.IsZero() && !lastChange.After(tombstoneDeadline) {
				eligible = true
			}
		}
		if !eligible {
			continue
		}

		res.Eligible++
		if batch > 0 && res.Swept >= batch {
			res.Truncated = true
			continue
		}
		if opts.DryRun {
			// DryRun 只报告不删。IDs 记"将要删除"的，Swept 保持 0，
			// 调用方靠 Eligible/IDs 判断规模；Truncated 仍按批次口径给出，
			// 便于判断"一次删得完还是需要多轮"。
			res.IDs = append(res.IDs, info.LockId)
			continue
		}

		switch err := storage.DeleteWithVersion(ctx, info.LockId, info.Version, info); {
		case err == nil:
			res.Swept++
			res.IDs = append(res.IDs, info.LockId)
		case errors.Is(err, ErrVersionMiss), errors.Is(err, ErrLockNotFound):
			// 遍历期间被并发改动/已删除，不是故障。
			res.Failed++
		default:
			res.Failed++
			// 单个记录删除失败不应中断整轮清理；继续扫完，下一轮再试。
		}
	}

	res.Duration = time.Since(start)
	return res, nil
}

// tombstoneLastChange 取已释放记录"最后一次变更"的时间。
//
// 墓碑释放时 LeaseExpireTime 被写成释放时刻（见 unlockReleaseByTombstone），
// 所以对已释放记录它恰好就是释放时间；它能晚于 LockBeginTime，取两者较大值最稳妥。
func tombstoneLastChange(info *storage.LockInformation) time.Time {
	last := info.LockBeginTime
	if info.LeaseExpireTime.After(last) {
		last = info.LeaseExpireTime
	}
	return last
}
