package localstate

import (
	"context"
	"path/filepath"
	"sync"
)

var locks PathLocks

func Lock(path string) func() {
	key, _ := filepath.Abs(path)
	release, _ := locks.Acquire(context.Background(), key)
	return release
}

// PathLocks serializes operations on each canonical path. Both owners and
// waiters pin the same entry until the last one releases or cancels.
type PathLocks struct {
	mu    sync.Mutex
	paths map[string]*pathLock
}
type pathLock struct {
	held chan struct{}
	refs int
}

func (l *PathLocks) Acquire(ctx context.Context, path string) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	l.mu.Lock()
	if l.paths == nil {
		l.paths = make(map[string]*pathLock)
	}
	lock := l.paths[path]
	if lock == nil {
		lock = &pathLock{held: make(chan struct{}, 1)}
		l.paths[path] = lock
	}
	lock.refs++
	l.mu.Unlock()

	select {
	case <-ctx.Done():
		l.drop(path, lock)
		return nil, ctx.Err()
	case lock.held <- struct{}{}:
		return func() { <-lock.held; l.drop(path, lock) }, nil
	}
}

func (l *PathLocks) drop(path string, lock *pathLock) {
	l.mu.Lock()
	defer l.mu.Unlock()
	lock.refs--
	if lock.refs == 0 {
		delete(l.paths, path)
	}
}
