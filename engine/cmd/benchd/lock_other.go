//go:build !unix

package main

// acquireLock is a no-op where flock is unavailable (the engine runs in a Linux container).
func acquireLock(dir string) (func(), error) { return func() {}, nil }
