package storage_lock

import (
	"errors"

	"github.com/storage-lock/go-storage"
)

// ErrLockIdEmpty 参数相关的参数检查
var (
	ErrOwnerIdEmpty         = errors.New("owner id can not be empty")
	ErrInvalidOptions       = errors.New("invalid storage lock options")
	ErrStorageNil           = errors.New("storage can not be nil")
	ErrCallbackNil          = errors.New("lock callback can not be nil")
	ErrRetryInterval        = errors.New("VersionMissRetryInterval must not be negative")
	ErrUnlockTimeout        = errors.New("UnlockTimeout must not be negative")
	ErrLeaseExpired         = errors.New("lock lease expired")
	ErrVersionExhausted     = errors.New("lock version exhausted")
	ErrLockIdEmpty          = errors.New("lock id can not empty")
	ErrLeaseExpireAfter     = errors.New("LeaseExpireAfter must > time.Second * 3 ")
	ErrLeaseRefreshInterval = errors.New("LeaseRefreshInterval must be positive and less than LeaseExpireAfter")
	// ErrLeaseRefreshIntervalTooClose 续租刷新间隔与租约过期时间过于接近。
	// 若 LeaseExpireAfter - LeaseRefreshInterval 的余量过小，一次续租的网络抖动/存储延迟
	// 就可能让租约在下一次刷新完成前过期，被他人合法抢占，破坏互斥性（漏洞 I）。
	ErrLeaseRefreshIntervalTooClose = errors.New("LeaseRefreshInterval too close to LeaseExpireAfter, leave enough margin for renewal jitter")
	// ErrMaxReentrantDepth 可重入深度达到上限。零表示不限制。
	ErrMaxReentrantDepth = errors.New("lock reentrant depth exceeded")
)

var (

	// ErrLockFailed 尝试加锁失败
	ErrLockFailed = errors.New("lock failed")

	// ErrLockBusy 锁在被其它人持有着
	ErrLockBusy = errors.New("lock busy")

	// ErrLockAlreadyExists 锁已经存在，无法继续进行给定操作。
	// 别名到 go-storage 的同名哨兵（同一个错误对象）：Storage.CreateWithVersion 也返回它。
	ErrLockAlreadyExists = storage.ErrLockAlreadyExists

	// ErrUnlockFailed 锁释放失败，锁是自己的，但由于种种原因释放失败了
	ErrUnlockFailed = errors.New("unlock failed")

	// ErrLockNotFound 要操作的锁不存在，本来无一物，何处染尘埃，无法在不存在的锁上施加操作。
	// 别名到 go-storage 的同名哨兵（同一个错误对象）：Storage 层的 Get 也返回它。
	ErrLockNotFound = storage.ErrLockNotFound

	// ErrLockNotBelongYou 尝试释放不属于自己的锁，一般情况下不应该有这个错误，除非发生了越权操作
	ErrLockNotBelongYou = errors.New("lock does not belong to this owner")

	// ErrLockRefreshFailed 刷新锁的过期时间时出错
	ErrLockRefreshFailed = errors.New("lock refresh failed")

	// ErrUpgradeConflict 读锁升级时还有其他读者，升级被拒绝，原读锁保持不变。
	ErrUpgradeConflict = errors.New("read lock upgrade conflicts with other readers")

	// ErrNotYourTurn 公平锁的排队顺序还没轮到这个持有者。
	// 锁空闲不等于可以获取，排在前面的等待者退出之前都会返回这个错误。
	ErrNotYourTurn = errors.New("fair lock queue has not reached this owner")

	// ErrQueryClockUnavailable 查询锁状态时无法从存储读取可靠时间。
	// ListHeldLocks/CountLocks 判定租约是否过期必须用存储时间（多机时钟可能偏移），
	// 存储读不到时间时不退回本机时钟，而是把这个错误交给调用方。
	ErrQueryClockUnavailable = errors.New("query requires a storage clock but storage GetTime failed")
)

var (
	// ErrVersionMiss 版本未命中（CAS 比较失败）。
	// 定义在 go-storage，这里只是别名（同一个错误对象），errors.Is 两边等价。
	ErrVersionMiss = storage.ErrVersionMiss

	// ErrOwnerCanOnlyOne 锁的拥有者只能有一个，这是尝试给锁指定了多个 owner 时会返回的错误
	ErrOwnerCanOnlyOne = errors.New("lock owner only one")
)

var (

	// ErrStorageCapabilityMissing 存储实现缺少分布式锁的必要能力
	// 当 Storage 实现的 Capabilities() 方法返回值中缺少 CapabilityCAS 或 CapabilityReliableTime 时会返回此错误
	// 这意味着该存储实现无法保证锁的正确性，不应被用于生产环境
	ErrStorageCapabilityMissing = errors.New("storage missing required capabilities for distributed lock")
)
