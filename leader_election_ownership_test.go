package storage_lock

import (
	"context"
	"testing"
	"time"

	go_storage "github.com/storage-lock/go-storage"
	"github.com/stretchr/testify/require"
)

// 选主的失主检测回归测试。
//
// 缺陷背景：LeaderElection 只是把 StorageLock 的事件订阅转发到 leaderCh，从不观察
// 看门狗确认的持有权丢失，也不改写 isLeader。于是 leader 的记录被删除或被别的
// 进程接管之后，Leader() 已经返回新的持有者或 ErrLockNotFound、Observe 也收到了新的
// leader，而 IsLeader() 仍然返回 true —— 旧 leader 的业务守护会与接管方同时执行。
// 下面两个用例分别覆盖「记录被删除」和「记录被别的进程接管」两条路径。

const (
	// leTestLease 是测试用租约时长。默认 5 分钟租约无法在秒级内完成失主检测。
	leTestLease = 3 * time.Second
	// leTestRefreshInterval 是看门狗的续租间隔，受租约余量规则约束需 <= 租约的 2/3。
	leTestRefreshInterval = 500 * time.Millisecond
)

// newLeaderElectionForTest 用短租约创建选举实例，方便在测试时限内观察到失主。
func newLeaderElectionForTest(t *testing.T, store go_storage.Storage, electionId, participantId string) *LeaderElection {
	t.Helper()
	options := NewStorageLockOptions().
		SetLeaseExpireAfter(leTestLease).
		SetLeaseRefreshInterval(leTestRefreshInterval).
		SetVersionMissRetryInterval(10 * time.Millisecond)
	le, err := NewLeaderElectionWithOptions(store, electionId, participantId, options)
	require.NoError(t, err)
	t.Cleanup(func() { _ = le.Close() })
	return le
}

// campaignAsLeader 竞选并确认已成为 leader。
func campaignAsLeader(t *testing.T, le *LeaderElection) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, le.Campaign(ctx))
	require.True(t, le.IsLeader())
}

// drainLeaderCh 以超时方式逐条读取 leaderCh，直到读到期望值或超时。
// 返回读到的全部值，便于断言事件没有被静默吞掉。
func drainLeaderCh(t *testing.T, ch <-chan string, want string, timeout time.Duration) []string {
	t.Helper()
	deadline := time.After(timeout)
	var got []string
	for {
		select {
		case v := <-ch:
			got = append(got, v)
			if v == want {
				return got
			}
		case <-deadline:
			return got
		}
	}
}

// TestLeaderElectionLosesLeadershipWhenRecordDeleted 覆盖「记录被删除」路径：
// leader 的记录被外部删掉之后，LeaderElection 必须在看门狗确认失主时把 IsLeader 改回
// false，并向 Observe 通道推一条空值通知（表示当前没有 leader）。
func TestLeaderElectionLosesLeadershipWhenRecordDeleted(t *testing.T) {
	store := newMockSubscribeStorage()
	store.emitWatch = true
	le := newLeaderElectionForTest(t, store, "le-deleted", "alice")
	// 先拿 Observe，确保订阅已建立，后续推空值不会被丢掉。
	ch := le.Observe()
	_ = drainLeaderCh(t, ch, "alice", 200*time.Millisecond)
	campaignAsLeader(t, le)

	require.NoError(t, storeDeleteAll(store, "le-deleted"))

	require.Eventually(t, func() bool {
		return !le.IsLeader()
	}, 8*time.Second, 20*time.Millisecond, "IsLeader 在记录被删除后必须变为 false")

	got := drainLeaderCh(t, ch, "", 2*time.Second)
	require.Equal(t, "", got[len(got)-1], "失主后 Observe 应收到空值通知")

	_, err := le.Leader(context.Background())
	require.ErrorIs(t, err, ErrLockNotFound, "记录已删除时 Leader() 应返回 ErrLockNotFound")
}

// TestLeaderElectionLosesLeadershipWhenTakenOver 覆盖「记录被别的进程接管」路径：
// 另一个进程（bob）把自己的租约写在同一条记录上并把版本推高，alice 的看门狗续租必然
// 版本 miss，确认失主后 IsLeader 必须变 false，Observe 推空值，Leader() 返回 bob。
func TestLeaderElectionLosesLeadershipWhenTakenOver(t *testing.T) {
	store := newMockSubscribeStorage()
	store.emitWatch = true
	le := newLeaderElectionForTest(t, store, "le-taken-over", "alice")
	ch := le.Observe()
	_ = drainLeaderCh(t, ch, "alice", 200*time.Millisecond)
	campaignAsLeader(t, le)

	require.NoError(t, storeTakeOver(store, "le-taken-over", "bob"))

	require.Eventually(t, func() bool {
		return !le.IsLeader()
	}, 8*time.Second, 20*time.Millisecond, "IsLeader 在记录被接管后必须变为 false")

	got := drainLeaderCh(t, ch, "", 2*time.Second)
	require.Equal(t, "", got[len(got)-1], "失主后 Observe 应收到空值通知")

	owner, err := le.Leader(context.Background())
	require.NoError(t, err)
	require.Equal(t, "bob", owner)
}

// TestLeaderElectionLostNotificationIsIdempotentAndNonBlocking 覆盖验收标准 #2 的其余部分：
//   - 失主通知幂等：看门狗回调与存储 Watch 转发两个路径都会走 markLost，通道里不能出现
//     一串重复的空值；
//   - 不阻塞：leaderCh 被推满时，失主通知也不能卡住看门狗或存储 Watch 转发协程；
//   - 不丢已有订阅事件：竞选时订阅回放的 "alice" 必须已经送达，失主前推送的 leader 事件
//     也不会被 markLost 吃掉。
func TestLeaderElectionLostNotificationIsIdempotentAndNonBlocking(t *testing.T) {
	store := newMockSubscribeStorage()
	store.emitWatch = true
	lostCh := make(chan error, 4)
	options := NewStorageLockOptions().
		SetLeaseExpireAfter(leTestLease).
		SetLeaseRefreshInterval(leTestRefreshInterval).
		SetVersionMissRetryInterval(10 * time.Millisecond).
		SetOnLockLost(func(err error) { lostCh <- err })
	le, err := NewLeaderElectionWithOptions(store, "le-idempotent", "alice", options)
	require.NoError(t, err)
	t.Cleanup(func() { _ = le.Close() })

	ch := le.Observe()
	_ = drainLeaderCh(t, ch, "alice", 200*time.Millisecond)
	campaignAsLeader(t, le)
	_ = drainLeaderCh(t, ch, "alice", 200*time.Millisecond)

	require.NoError(t, storeDeleteAll(store, "le-idempotent"))

	// 用户自己的 OnLockLost 必须仍然被调用（领选层串联它而不是覆盖）。
	select {
	case <-lostCh:
	case <-time.After(8 * time.Second):
		t.Fatal("用户提供的 OnLockLost 没有被调用")
	}
	require.Eventually(t, func() bool { return !le.IsLeader() }, 2*time.Second, 10*time.Millisecond)

	got := drainLeaderCh(t, ch, "", 2*time.Second)
	require.Equal(t, "", got[len(got)-1], "失主后 Observe 应收到空值通知")
	// 失主通知只应产生一条空值。
	empties := 0
	for _, v := range got {
		if v == "" {
			empties++
		}
	}
	require.Equal(t, 1, empties, "失主通知必须幂等，不能推出多条空值: %v", got)

	// 通道塞满后失主通知不能阻塞：把 leaderCh 灌满，再触发一次 markLost 检查立即返回。
	for i := 0; i < cap(le.leaderCh)+4; i++ {
		select {
		case le.leaderCh <- "filler":
			continue
		default:
		}
		break
	}
	done := make(chan struct{})
	go func() {
		le.markLost()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("leaderCh 满时 markLost 阻塞了")
	}
}

// TestLeaderElectionForwardKeepsStateConsistent 覆盖纯事件转发路径（不经过看门狗回调）：
// 存储 Watch 直接送来一条新 owner 的记录时，也要把本地 isLeader 清掉并把新的 leader 转出去，
// 不能只在 LockCount==0 时推空值而漏掉"记录已被别人接管"这种情况。
func TestLeaderElectionForwardKeepsStateConsistent(t *testing.T) {
	store := newMockSubscribeStorage()
	store.emitWatch = true
	le := newLeaderElectionForTest(t, store, "le-forward", "alice")
	ch := le.Observe()
	_ = drainLeaderCh(t, ch, "alice", 200*time.Millisecond)
	campaignAsLeader(t, le)

	// 模拟存储 Watch 送来"bob 持有"的记录，避开看门狗（不删也不改存储里的真实记录）。
	store.PushWatchEvent("le-forward", &go_storage.LockInformation{
		LockId:          "le-forward",
		OwnerId:         "bob",
		LockCount:       1,
		Version:         9,
		LeaseExpireTime: time.Now().Add(leTestLease),
	})

	require.Eventually(t, func() bool { return !le.IsLeader() }, 2*time.Second, 10*time.Millisecond,
		"收到别人的记录时 IsLeader 必须变 false")
	got := drainLeaderCh(t, ch, "bob", 2*time.Second)
	require.Contains(t, got, "bob", "新的 leader 必须被转发，而不是只推空值: %v", got)
}

// storeDeleteAll 模拟外部进程删掉记录：存储层直接删，不经过本实例的 UnLock。
func storeDeleteAll(store *mockSubscribeStorage, lockId string) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	delete(store.data, lockId)
	return nil
}

// storeTakeOver 模拟外部进程（otherOwner）合法接管：用比原记录更高的版本重写记录，
// 并设置新的租约到期时刻。版本必须单调递增，否则存储的 CAS 会认为没有变化。
func storeTakeOver(store *mockSubscribeStorage, lockId, otherOwner string) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	info, ok := store.data[lockId]
	if !ok || info == nil {
		return nil
	}
	next, err := nextVersion(info.Version)
	if err != nil {
		return err
	}
	newInfo := &go_storage.LockInformation{
		LockId:          lockId,
		OwnerId:         otherOwner,
		LockCount:       1,
		Version:         next,
		LockBeginTime:   time.Now(),
		LeaseExpireTime: time.Now().Add(leTestLease),
	}
	store.data[lockId] = newInfo
	return nil
}
