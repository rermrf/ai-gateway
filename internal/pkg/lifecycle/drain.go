// Package lifecycle 提供进程停机期间可共享的生命周期状态。
package lifecycle

import "sync"

// Drain 在开始排空时拒绝新连接，并调用已注册连接的关闭函数。
type Drain struct {
	mu      sync.Mutex
	started bool
	nextID  uint64
	closers map[uint64]func()
}

// NewDrain 创建一个尚未开始排空的生命周期状态。
func NewDrain() *Drain {
	return &Drain{closers: make(map[uint64]func())}
}

// IsDraining 返回进程是否已开始排空。
func (d *Drain) IsDraining() bool {
	if d == nil {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.started
}

// Register 注册连接关闭回调。排空已开始时会立即执行 callback 并返回 false。
// 返回的注销函数可在连接正常结束时调用。
func (d *Drain) Register(callback func()) (unregister func(), accepted bool) {
	if d == nil || callback == nil {
		return func() {}, true
	}
	d.mu.Lock()
	if d.started {
		d.mu.Unlock()
		callback()
		return func() {}, false
	}
	d.nextID++
	id := d.nextID
	d.closers[id] = callback
	d.mu.Unlock()

	return func() {
		d.mu.Lock()
		delete(d.closers, id)
		d.mu.Unlock()
	}, true
}

// Begin 标记实例进入排空状态，并关闭已注册的长连接。重复调用安全。
func (d *Drain) Begin() {
	if d == nil {
		return
	}
	d.mu.Lock()
	if d.started {
		d.mu.Unlock()
		return
	}
	d.started = true
	callbacks := make([]func(), 0, len(d.closers))
	for _, callback := range d.closers {
		callbacks = append(callbacks, callback)
	}
	clear(d.closers)
	d.mu.Unlock()

	for _, callback := range callbacks {
		callback()
	}
}
