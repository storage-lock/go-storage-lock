package storage_lock

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/storage-lock/go-events"
)

// LockMetrics 统计当前进程观察到的锁事件。
// 它只做计数与延迟分布，不连接外部监控系统；Prometheus 或 OpenTelemetry 可以读取 Snapshot 后再导出。
// 计数按事件到达累加，不跨进程，也不代表存储里的全局次数。
type LockMetrics struct {
	acquired   atomic.Uint64
	busy       atomic.Uint64
	expired    atomic.Uint64
	renewed    atomic.Uint64
	lost       atomic.Uint64
	waitChange atomic.Uint64

	// acquireLatency 记录"从发起到拿到"的总耗时，含重试与等待。
	acquireLatency *LatencyHistogram
	// waitDuration 记录每次获取过程中累计的休眠时长（所有 ActionSleep 的 PayloadSleep 之和）。
	// 与 acquireLatency 一起看：差值就是真正花在存储 RPC 与 CAS 上的时间。
	waitDuration *LatencyHistogram

	mu      sync.Mutex
	pending map[string]pendingAcquire
}

// pendingAcquire 是一次尚未结束的获取动作。按事件树的 RootID 索引：
// 同一个根事件派生的所有子事件都带同一个 RootID，所以 Begin 与 Success
// 即使分散在多个子事件里也能配对。
type pendingAcquire struct {
	started time.Time
	waited  time.Duration
}

// maxPendingAcquires 是待配对获取动作的上限。
// 正常情况下成功时会删除、失败时会清理；这里只是防御事件监听器漏掉收尾动作
// （例如调用方直接 panic 打断了 Lock）导出的无界增长。
const maxPendingAcquires = 8192

// LockMetricsSnapshot 是某一时刻的计数副本。
type LockMetricsSnapshot struct {
	Acquired        uint64
	Busy            uint64
	Expired         uint64
	Renewed         uint64
	Lost            uint64
	WaitQueueChange uint64
	// AcquireLatency 是从发起到成功拿到锁的耗时分布。
	AcquireLatency HistogramSnapshot
	// WaitDuration 是每次获取过程中累计休眠时长的分布。
	WaitDuration HistogramSnapshot
}

// NewLockMetrics 创建一个空计数器。把它的 Listener 放进 StorageLockOptions.EventListeners 后才开始计数。
func NewLockMetrics() *LockMetrics {
	return NewLockMetricsWithBuckets(DefaultLatencyBuckets)
}

// NewLockMetricsWithBuckets 用自定义桶边界创建。边界为空或全为非正值时退回默认桶。
func NewLockMetricsWithBuckets(bounds []time.Duration) *LockMetrics {
	return &LockMetrics{
		acquireLatency: NewLatencyHistogram(bounds),
		waitDuration:   NewLatencyHistogram(bounds),
		pending:        make(map[string]pendingAcquire),
	}
}

// Snapshot 返回当前计数。读取与事件回调并发时，各项都是原子的，但各项之间不是同一个瞬间。
func (m *LockMetrics) Snapshot() LockMetricsSnapshot {
	if m == nil {
		return LockMetricsSnapshot{}
	}
	return LockMetricsSnapshot{
		Acquired:        m.acquired.Load(),
		Busy:            m.busy.Load(),
		Expired:         m.expired.Load(),
		Renewed:         m.renewed.Load(),
		Lost:            m.lost.Load(),
		WaitQueueChange: m.waitChange.Load(),
		AcquireLatency:  m.acquireLatency.Snapshot(),
		WaitDuration:    m.waitDuration.Snapshot(),
	}
}

// Listener 返回可挂到锁选项上的事件监听器。
func (m *LockMetrics) Listener() events.Listener {
	return events.NewListenerWrapper("storage-lock-metrics", m.On)
}

// On 按事件类型累加，并按事件树配对计算延迟。不认识的事件忽略。
func (m *LockMetrics) On(_ context.Context, e *events.Event) {
	if m == nil || e == nil {
		return
	}
	rootID := e.RootID
	if rootID == "" {
		rootID = e.ID
	}

	var (
		beginAction  *events.Action
		succeed      bool
		abandon      bool
		waited       time.Duration
		waitedKnown  bool
		acquiredHere bool
	)
	for _, action := range e.Actions {
		if action == nil {
			continue
		}
		switch action.Name {
		case ActionLockBegin, ActionRLockBegin, ActionWLockBegin:
			beginAction = action
		case ActionLockSuccess, ActionRLockSuccess, ActionWLockSuccess:
			succeed = true
			acquiredHere = true
		case ActionLockFinish, ActionLockError, ActionRLockError, ActionWLockError, ActionTimeout, ActionUpgradeError:
			abandon = true
		case ActionSleep:
			if d, ok := sleepPayload(action); ok {
				waited += d
				waitedKnown = true
			}
		}
	}

	// 注意事件是按"每个动作单独 fork 一个子事件"发布的：Begin / Sleep / Success /
	// Finish 分别落在不同事件里，但共享同一个 RootID，所以这里按 RootID 累积状态。
	if beginAction != nil {
		m.beginAcquire(rootID, actionStart(beginAction, e))
	}
	if succeed {
		m.finishAcquire(rootID, e.EndTime)
	} else {
		if waitedKnown {
			m.noteSleep(rootID, waited)
		}
		if abandon {
			m.discardAcquire(rootID)
		}
	}
	if acquiredHere {
		m.acquired.Add(1)
	}

	switch e.EventType {
	case events.EventTypeBusy:
		m.busy.Add(1)
	case events.EventTypeExpired:
		m.expired.Add(1)
	case events.EventTypeRenewed:
		m.renewed.Add(1)
	case events.EventTypeLost:
		m.lost.Add(1)
	case events.EventTypeWaitChanged:
		m.waitChange.Add(1)
	}
}

// sleepPayload 取出 ActionSleep 计划休眠时长。payload 里是 time.Duration（见 storage_lock_lock.go）。
// 其它进程通过 JSON 传过来的 payload 可能是字符串，这里一并接受。
func sleepPayload(action *events.Action) (time.Duration, bool) {
	if action == nil {
		return 0, false
	}
	v, ok := action.GetPayload(PayloadSleep)
	if !ok {
		return 0, false
	}
	switch d := v.(type) {
	case time.Duration:
		return d, true
	case string:
		if parsed, err := time.ParseDuration(d); err == nil {
			return parsed, true
		}
	}
	return 0, false
}

// actionStart 取动作起点；动作未带 StartTime 时退回事件起点。
func actionStart(action *events.Action, e *events.Event) time.Time {
	if action != nil && action.StartTime != nil && !action.StartTime.IsZero() {
		return *action.StartTime
	}
	if e != nil && e.StartTime != nil {
		return *e.StartTime
	}
	return time.Now()
}

func (m *LockMetrics) beginAcquire(rootID string, start time.Time) {
	if rootID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// 同一根事件只会处理一次 Begin；重复调用保留最早的时间。
	if prev, ok := m.pending[rootID]; ok && prev.started.Before(start) {
		return
	}
	if len(m.pending) >= maxPendingAcquires {
		// 正常路径下 pending 会被收尾删除；走到这里说明有获取既没成功也没失败收尾，
		// 说明监听器漏了事件或调用方被打断。清空比无限增长更安全。
		m.pending = make(map[string]pendingAcquire)
	}
	m.pending[rootID] = pendingAcquire{started: start}
}

func (m *LockMetrics) noteSleep(rootID string, d time.Duration) {
	if rootID == "" || d <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.pending[rootID]
	if !ok {
		return
	}
	p.waited += d
	m.pending[rootID] = p
}

// finishAcquire 在成功时记一次延迟并清理。没有起点时不记（例如监听器是中途才挂上的）。
func (m *LockMetrics) finishAcquire(rootID string, end *time.Time) {
	if rootID == "" {
		return
	}
	m.mu.Lock()
	p, ok := m.pending[rootID]
	delete(m.pending, rootID)
	m.mu.Unlock()
	if !ok {
		return
	}
	finish := time.Now()
	if end != nil && !end.IsZero() {
		finish = *end
	}
	if d := finish.Sub(p.started); d > 0 {
		m.acquireLatency.Observe(d)
	}
	if p.waited > 0 {
		m.waitDuration.Observe(p.waited)
	}
}

func (m *LockMetrics) discardAcquire(rootID string) {
	if rootID == "" {
		return
	}
	m.mu.Lock()
	delete(m.pending, rootID)
	m.mu.Unlock()
}
