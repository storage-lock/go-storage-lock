package storage_lock

import (
	"context"
	"errors"
	"fmt"
	go_iterator "github.com/golang-infrastructure/go-iterator"
	go_storage "github.com/storage-lock/go-storage"
	"github.com/stretchr/testify/assert"
	"sync"
	"testing"
	"time"
)

// mockFairStorage 用于公平锁测试的 mock 存储
type mockFairStorage struct {
	data    map[string]*go_storage.LockInformation
	watchCh map[string]chan *go_storage.LockInformation
	mu      sync.RWMutex
	closed  bool
	caps    []go_storage.StorageCapability
}

func newMockFairStorage() *mockFairStorage {
	return &mockFairStorage{
		data:    make(map[string]*go_storage.LockInformation),
		watchCh: make(map[string]chan *go_storage.LockInformation),
		caps: []go_storage.StorageCapability{
			go_storage.CapabilityCAS,
			go_storage.CapabilityReliableTime,
			go_storage.CapabilityWatch,
		},
	}
}

func (m *mockFairStorage) Capabilities() []go_storage.StorageCapability {
	return m.caps
}

func (m *mockFairStorage) CreateWithVersion(ctx context.Context, lockId string, version go_storage.Version, info *go_storage.LockInformation) error {
	m.mu.Lock()
	if _, exists := m.data[lockId]; exists {
		m.mu.Unlock()
		return ErrLockAlreadyExists
	}
	m.data[lockId] = info
	m.mu.Unlock()
	m.notifyWatch(lockId, info)
	return nil
}

func (m *mockFairStorage) UpdateWithVersion(ctx context.Context, lockId string, expectedVersion, newVersion go_storage.Version, info *go_storage.LockInformation) error {
	m.mu.Lock()
	existing, exists := m.data[lockId]
	if !exists {
		m.mu.Unlock()
		return ErrLockNotFound
	}
	if existing.Version != expectedVersion {
		m.mu.Unlock()
		return ErrVersionMiss
	}
	m.data[lockId] = info
	ch := m.watchCh[lockId]
	m.mu.Unlock()
	if ch != nil {
		select {
		case ch <- info:
		default:
		}
	}
	return nil
}

func (m *mockFairStorage) DeleteWithVersion(ctx context.Context, lockId string, expectedVersion go_storage.Version, info *go_storage.LockInformation) error {
	m.mu.Lock()
	existing, exists := m.data[lockId]
	if !exists {
		m.mu.Unlock()
		return ErrLockNotFound
	}
	if existing.Version != expectedVersion {
		m.mu.Unlock()
		return ErrVersionMiss
	}
	delete(m.data, lockId)
	ch := m.watchCh[lockId]
	m.mu.Unlock()
	if ch != nil {
		select {
		case ch <- nil:
		default:
		}
	}
	return nil
}

func (m *mockFairStorage) Get(ctx context.Context, lockId string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	info, exists := m.data[lockId]
	if !exists {
		return "", ErrLockNotFound
	}
	return info.ToJsonString(), nil
}

func (m *mockFairStorage) GetTime(ctx context.Context) (time.Time, error) {
	return time.Now(), nil
}

func (m *mockFairStorage) List(ctx context.Context) (go_iterator.Iterator[*go_storage.LockInformation], error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	items := make([]*go_storage.LockInformation, 0, len(m.data))
	for _, info := range m.data {
		items = append(items, info)
	}
	return go_iterator.FromSlice(items), nil
}

func (m *mockFairStorage) Close(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	return nil
}

func (m *mockFairStorage) Init(ctx context.Context) error {
	return nil
}

func (m *mockFairStorage) GetName() string {
	return "mock-fair-storage"
}

func (m *mockFairStorage) Watch(ctx context.Context, lockId string) (<-chan *go_storage.LockInformation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ch, exists := m.watchCh[lockId]
	if !exists {
		ch = make(chan *go_storage.LockInformation, 1)
		m.watchCh[lockId] = ch
	}
	return ch, nil
}

func (m *mockFairStorage) notifyWatch(lockId string, info *go_storage.LockInformation) {
	m.mu.RLock()
	ch, exists := m.watchCh[lockId]
	m.mu.RUnlock()
	if exists {
		select {
		case ch <- info:
		default:
		}
	}
}

// --------------------------------------------------------------------
// FairStorageLock 测试
// --------------------------------------------------------------------

func TestFairStorageLock_BasicLockUnlock(t *testing.T) {
	storage := newMockFairStorage()
	lock, err := NewFairStorageLock(storage, "test-fair-basic")
	assert.NoError(t, err)

	ctx := context.Background()
	ownerId := "owner-1"

	err = lock.Lock(ctx, ownerId)
	assert.NoError(t, err)

	infoStr, err := storage.Get(ctx, "test-fair-basic")
	assert.NoError(t, err)
	info, err := go_storage.LockInformationFromJsonString(infoStr)
	assert.NoError(t, err)
	assert.Equal(t, ownerId, info.OwnerId)
	assert.Equal(t, 1, info.LockCount)

	err = lock.UnLock(ctx, ownerId)
	assert.NoError(t, err)

	infoStr, err = storage.Get(ctx, "test-fair-basic")
	assert.NoError(t, err)
	info, err = go_storage.LockInformationFromJsonString(infoStr)
	assert.NoError(t, err)
	assert.Equal(t, 0, info.LockCount)
}

// FIFO 顺序：两个等待者按发起顺序排队，持锁者释放后必须严格按队列顺序逐个拿到锁。
// 断言只依赖 acquireOrder 的写入顺序，不靠 sleep 猜时序。
func TestFairStorageLock_FIFOOrder(t *testing.T) {
	storage := newMockFairStorage()
	lock, err := NewFairStorageLock(storage, "test-fair-fifo")
	assert.NoError(t, err)

	ctx := context.Background()
	assert.NoError(t, lock.Lock(ctx, "owner-1"))

	var mu sync.Mutex
	var acquireOrder []string
	errCh := make(chan error, 2)

	// 依次启动两个等待者，每启动一个都等它真正入队（QueueLength 达到预期值），
	// 保证队列顺序 == 启动顺序。
	for i, owner := range []string{"owner-2", "owner-3"} {
		owner := owner
		wantQueue := i + 1
		go func() {
			if err := lock.Lock(ctx, owner); err != nil {
				errCh <- err
				return
			}
			mu.Lock()
			acquireOrder = append(acquireOrder, owner)
			mu.Unlock()
			errCh <- lock.UnLock(ctx, owner)
		}()
		assert.Eventually(t, func() bool { return lock.QueueLength() == wantQueue }, time.Second, time.Millisecond)
	}

	// 队列已满两人后，owner-1 释放：必须 owner-2 先拿到、owner-3 后拿到。
	assert.NoError(t, lock.UnLock(ctx, "owner-1"))
	assert.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(acquireOrder) == 2
	}, 2*time.Second, time.Millisecond)

	mu.Lock()
	assert.Equal(t, []string{"owner-2", "owner-3"}, acquireOrder, "等待者必须按入队顺序拿到锁")
	mu.Unlock()

	for i := 0; i < 2; i++ {
		assert.NoError(t, <-errCh)
	}
	assert.Equal(t, 0, lock.QueueLength())
}

func TestFairStorageLock_Timeout(t *testing.T) {
	storage := newMockFairStorage()
	lock, err := NewFairStorageLock(storage, "test-fair-timeout")
	assert.NoError(t, err)

	owner1 := "owner-1"
	ctx := context.Background()
	err = lock.Lock(ctx, owner1)
	assert.NoError(t, err)

	owner2 := "owner-2"
	ctxWithTimeout, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()

	start := time.Now()
	err = lock.Lock(ctxWithTimeout, owner2)
	elapsed := time.Since(start)

	assert.Error(t, err)
	assert.True(t, errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrLockBusy) || errors.Is(err, ErrVersionMiss),
		"超时或锁忙错误: %v", err)
	assert.True(t, elapsed >= 40*time.Millisecond, "应在超时前等待足够长时间")
}

func TestFairStorageLock_CancelContext(t *testing.T) {
	storage := newMockFairStorage()
	lock, err := NewFairStorageLock(storage, "test-fair-cancel")
	assert.NoError(t, err)

	owner1 := "owner-1"
	ctx := context.Background()
	err = lock.Lock(ctx, owner1)
	assert.NoError(t, err)

	owner2 := "owner-2"
	ctx, cancel := context.WithCancel(ctx)
	cancel()

	err = lock.Lock(ctx, owner2)
	assert.Error(t, err)
	assert.True(t, errors.Is(err, context.Canceled))
}

func TestFairStorageLock_NonOwnerUnlock(t *testing.T) {
	storage := newMockFairStorage()
	lock, err := NewFairStorageLock(storage, "test-fair-nonowner")
	assert.NoError(t, err)

	ctx := context.Background()
	owner1 := "owner-1"
	err = lock.Lock(ctx, owner1)
	assert.NoError(t, err)

	err = lock.UnLock(ctx, "owner-2")
	assert.Error(t, err)
	assert.True(t, errors.Is(err, ErrLockNotFound) || errors.Is(err, ErrLockNotBelongYou))

	infoStr, err := storage.Get(ctx, "test-fair-nonowner")
	assert.NoError(t, err)
	info, _ := go_storage.LockInformationFromJsonString(infoStr)
	assert.Equal(t, owner1, info.OwnerId)
}

func TestFairStorageLock_MultipleAcquireRelease(t *testing.T) {
	storage := newMockFairStorage()
	lock, err := NewFairStorageLock(storage, "test-fair-multi")
	assert.NoError(t, err)

	ctx := context.Background()
	ownerId := "owner-1"

	for i := 0; i < 5; i++ {
		err = lock.Lock(ctx, ownerId)
		assert.NoError(t, err, "第 %d 次获取锁失败", i+1)

		infoStr, _ := storage.Get(ctx, "test-fair-multi")
		info, _ := go_storage.LockInformationFromJsonString(infoStr)
		assert.Equal(t, ownerId, info.OwnerId)

		err = lock.UnLock(ctx, ownerId)
		assert.NoError(t, err, "第 %d 次释放锁失败", i+1)
	}
}

func TestFairStorageLock_WatchFailureFallback(t *testing.T) {
	storage := newMockFairStorage()
	storage.caps = []go_storage.StorageCapability{
		go_storage.CapabilityCAS,
		go_storage.CapabilityReliableTime,
	}

	lock, err := NewFairStorageLock(storage, "test-fair-fallback")
	assert.NoError(t, err)

	ctx := context.Background()
	ownerId := "owner-1"

	err = lock.Lock(ctx, ownerId)
	assert.NoError(t, err)

	err = lock.UnLock(ctx, ownerId)
	assert.NoError(t, err)
}

func TestFairStorageLock_ConcurrentWaiters(t *testing.T) {
	storage := newMockFairStorage()
	lock, err := NewFairStorageLock(storage, "test-fair-concurrent")
	assert.NoError(t, err)

	ctx := context.Background()
	results := make(chan string, 3)

	go func() {
		lock.Lock(ctx, "owner-1")
		time.Sleep(100 * time.Millisecond)
		lock.UnLock(ctx, "owner-1")
	}()

	time.Sleep(20 * time.Millisecond)

	go func() {
		lock.Lock(ctx, "owner-2")
		results <- "owner-2"
		lock.UnLock(ctx, "owner-2")
	}()

	go func() {
		lock.Lock(ctx, "owner-3")
		results <- "owner-3"
		lock.UnLock(ctx, "owner-3")
	}()

	var order []string
	timeout := time.After(5 * time.Second)
	for i := 0; i < 2; i++ {
		select {
		case r := <-results:
			order = append(order, r)
		case <-timeout:
			t.Fatal("测试超时")
		}
	}

	assert.Len(t, order, 2)
	assert.Contains(t, order, "owner-2")
	assert.Contains(t, order, "owner-3")
}

func TestFairStorageLock_Stress(t *testing.T) {
	storage := newMockFairStorage()
	lock, err := NewFairStorageLock(storage, "test-fair-stress")
	assert.NoError(t, err)

	ctx := context.Background()
	const goroutines = 10
	const iterations = 20

	var wg sync.WaitGroup
	wg.Add(goroutines)

	for g := 0; g < goroutines; g++ {
		go func(id int) {
			defer wg.Done()
			ownerId := fmt.Sprintf("owner-%d", id)
			for i := 0; i < iterations; i++ {
				err := lock.Lock(ctx, ownerId)
				if err != nil {
					if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrLockBusy) {
						continue
					}
					t.Errorf("goroutine %d iteration %d: unexpected error: %v", id, i, err)
					return
				}
				err = lock.UnLock(ctx, ownerId)
				if err != nil {
					t.Errorf("goroutine %d iteration %d: unlock error: %v", id, i, err)
					return
				}
			}
		}(g)
	}

	wg.Wait()
}
