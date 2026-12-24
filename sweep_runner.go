package storage_lock

// SweepRunner 把清理做成可启停的后台任务，供各个服务端复用。
//
// 所有服务端（http-api / gRPC / cloud-api）都需要同一套"墓碑不会无限增长"
// 的运维保证，而清理口径一旦各写一份就必然会漂移。这里只做一件事：
// 按固定间隔跑保守的 Sweep，并允许外部显式触发 SweepStale / 一次性 Sweep。
//
// 刻意不内置"自动清理僵尸"：租约过期判定依赖存储时钟，与锁算法共用同一时间源，
// 一旦时钟被校正（NTP 回拨/主机搬迁）就可能把刚被续租的记录误判成僵尸。
// 所以自动循环只清理墓碑，僵尸清理必须由运维显式触发。

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/storage-lock/go-storage"
)

// SweepRunnerOptions 是后台清理的配置。
type SweepRunnerOptions struct {
	// Storage 被清理的存储，必填。
	Storage storage.Storage
	// Retention 墓碑保留期，零值用 DefaultSweepRetention。
	Retention time.Duration
	// Interval 两轮清理之间的间隔，零值用 1 小时。
	Interval time.Duration
	// BatchSize 一轮最多删多少条，零值用 DefaultSweepBatchSize。
	BatchSize int
	// Prefix 非空时只清理该前缀下的记录。多租户共用存储时必须按租户设置，
	// 否则一个实例会删掉别的租户的墓碑。
	Prefix string
	// Logger 默认 slog 默认 logger。
	Logger *slog.Logger
	// Observer 可选，每轮清理后回调（用于打点）。
	Observer func(SweepResult)
}

// SweepRunner 是可启动/停止的后台清理器。
type SweepRunner struct {
	opts SweepRunnerOptions

	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

// NewSweepRunner 校验配置后构造。Storage 为空时返回错误。
func NewSweepRunner(opts SweepRunnerOptions) (*SweepRunner, error) {
	if opts.Storage == nil {
		return nil, errors.New("storage-lock: sweep runner requires a storage")
	}
	if opts.Retention == 0 {
		opts.Retention = DefaultSweepRetention
	}
	if opts.Interval <= 0 {
		opts.Interval = time.Hour
	}
	if opts.BatchSize == 0 {
		opts.BatchSize = DefaultSweepBatchSize
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	return &SweepRunner{opts: opts}, nil
}

// Interval 返回实际生效的清理间隔（零值会被兜底成 1h，调用方需要看到真实值）。
func (r *SweepRunner) Interval() time.Duration { return r.opts.Interval }

// Retention 返回实际生效的保留期。
func (r *SweepRunner) Retention() time.Duration { return r.opts.Retention }

// Start 启动后台循环，立即先跑一轮以便观察配置是否生效。
// 重复调用是幂等的：已经在跑就保持原样。
func (r *SweepRunner) Start(ctx context.Context) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancel != nil {
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	r.cancel = cancel
	r.done = make(chan struct{})

	go func(done chan struct{}) {
		defer close(done)
		tk := time.NewTicker(r.opts.Interval)
		defer tk.Stop()
		r.runOnce(runCtx)
		for {
			select {
			case <-runCtx.Done():
				return
			case <-tk.C:
				r.runOnce(runCtx)
			}
		}
	}(r.done)
}

// Stop 停止后台循环并等待当前一轮结束。未启动时是空操作。
func (r *SweepRunner) Stop() {
	r.mu.Lock()
	cancel, done := r.cancel, r.done
	r.cancel, r.done = nil, nil
	r.mu.Unlock()

	if cancel == nil {
		return
	}
	cancel()
	<-done
}

// Sweep 手动跑一轮保守清理（等价于包级 Sweep，带默认保留期/批次配置）。
func (r *SweepRunner) Sweep(ctx context.Context) (SweepResult, error) {
	return Sweep(ctx, r.opts.Storage, r.options(SweepOptions{}))
}

// SweepStale 手动清理僵尸。staleAfter 必须为正。
func (r *SweepRunner) SweepStale(ctx context.Context, staleAfter time.Duration) (SweepResult, error) {
	return SweepStale(ctx, r.opts.Storage, r.options(SweepOptions{}), staleAfter)
}

// DryRun 只统计默认规则下会删多少，不删除。
func (r *SweepRunner) DryRun(ctx context.Context) (SweepResult, error) {
	opts := r.options(SweepOptions{})
	opts.DryRun = true
	return Sweep(ctx, r.opts.Storage, opts)
}

func (r *SweepRunner) options(extra SweepOptions) SweepOptions {
	out := extra
	out.Retention = r.opts.Retention
	out.BatchSize = r.opts.BatchSize
	// 前缀是实例级的隔离边界，绝不能让单次调用覆盖：
	// 一旦运维传了空前缀就能删掉别的租户的记录。
	out.Prefix = r.opts.Prefix
	return out
}

func (r *SweepRunner) runOnce(ctx context.Context) {
	// 单轮加个上限，避免存储卡住时清理任务无限占着 goroutine。
	opCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	res, err := r.Sweep(opCtx)
	if err != nil {
		if ctx.Err() != nil {
			// 进程正在退出，不是故障。
			return
		}
		r.opts.Logger.Error("sweep failed", "event", "sweep_error", "err", err)
		return
	}
	// 每轮都打 debug：sweep 正常运行但"一条都没删"是最常见的误判场景
	// （比如所有记录都还被持有），没有这条日志就无法区分"没跑"和"跑了但没得删"。
	r.opts.Logger.Debug("sweep pass",
		"event", "sweep_pass",
		"swept", res.Swept,
		"eligible", res.Eligible,
		"skipped_held", res.SkippedHeld,
		"failed", res.Failed,
		"truncated", res.Truncated,
		"retention", r.opts.Retention.String())
	if res.Swept > 0 || res.Truncated {
		r.opts.Logger.Info("sweep swept",
			"event", "sweep_swept",
			"swept", res.Swept,
			"eligible", res.Eligible,
			"skipped_held", res.SkippedHeld,
			"failed", res.Failed,
			"truncated", res.Truncated,
			"duration_ms", res.Duration.Milliseconds())
	}
	if r.opts.Observer != nil {
		r.opts.Observer(res)
	}
}
