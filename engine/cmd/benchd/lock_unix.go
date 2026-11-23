//go:build unix

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// acquireLock takes an exclusive lock on <dir>/.runner.lock so that only one process (the API server or
// a one-shot run) drives Docker, PostgreSQL and the load generator at a time. Two of them at once would
// disturb each other's measurements. The lock is released when the process exits.
func acquireLock(dir string) (func(), error) {
	f, err := os.OpenFile(filepath.Join(dir, ".runner.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("another benchmark process is already running on this data directory (%s); stop it first", f.Name())
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}
