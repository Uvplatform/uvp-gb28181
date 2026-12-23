package recording

import "sync"

type keyedLockEntry struct {
	mu   sync.Mutex
	refs int
}

type keyedLocker[K comparable] struct {
	mu    sync.Mutex
	items map[K]*keyedLockEntry
}

func newKeyedLocker[K comparable]() *keyedLocker[K] {
	return &keyedLocker[K]{items: make(map[K]*keyedLockEntry)}
}

func (l *keyedLocker[K]) Lock(key K) func() {
	l.mu.Lock()
	entry := l.items[key]
	if entry == nil {
		entry = &keyedLockEntry{}
		l.items[key] = entry
	}
	entry.refs++
	l.mu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		l.mu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(l.items, key)
		}
		l.mu.Unlock()
	}
}
