//go:build unix

package store

import (
	"os"
	"syscall"
)

// Lock takes the sync lock, or says another sync holds it.
func Lock() (release func(), ok bool) {
	os.MkdirAll(Dir(), 0o700)
	f, err := os.OpenFile(path("sync.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		f.Close()
		return nil, false
	}
	return func() { syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, true
}

// Alive says whether a running status's process is still there.
func (s Status) Alive() bool {
	if !s.Running || s.PID <= 0 {
		return false
	}
	return syscall.Kill(s.PID, 0) == nil
}
