module github.com/storage-lock/go-storage-lock

go 1.23

require (
	github.com/golang-infrastructure/go-goroutine-id v0.0.0-20230917075314-f1af231c0b06
	github.com/golang-infrastructure/go-iterator v0.0.0-20230524171120-56988a9b127c
	github.com/storage-lock/go-events v0.0.5
	github.com/storage-lock/go-storage v0.1.0
	github.com/storage-lock/go-storage-events v0.0.5
	github.com/storage-lock/go-utils v0.0.2
	github.com/stretchr/testify v1.11.1
)

// 过渡期：ErrVersionMiss/ErrLockNotFound/ErrLockAlreadyExists 从 go-storage-lock 下沉到
// go-storage，这里必须指向本地同名模块。发布 go-storage 新 tag 并升级本仓库的
// go-storage 依赖后，删除这行 replace 即可，调用方无需任何改动（错误是同一对象）。
replace github.com/storage-lock/go-storage => ../go-storage

require (
	github.com/davecgh/go-spew v1.1.1 // indirect
	github.com/golang-infrastructure/go-pointer v0.0.5 // indirect
	github.com/golang-infrastructure/go-reflect-utils v0.0.0-20221130143747-965ef2eb09c3 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/kr/text v0.2.0 // indirect
	github.com/pmezard/go-difflib v1.0.0 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
)
