//go:build !unix

package store

import "os"

// Lock takes the sync lock: a file only one sync may create. A lock left
// by a sync that crashed is taken after an hour.
func Lock() (release func(), ok bool) {
	os.MkdirAll(Dir(), 0o700)
	p := path("sync.lock")
	if fi, err := os.Stat(p); err == nil && timeSince(fi.ModTime()) > hour {
		os.Remove(p)
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false
	}
	f.Close()
	return func() { os.Remove(p) }, true
}

// Alive says whether a running status's process may still be there.
func (s Status) Alive() bool { return s.Running && timeSince(s.Started) < hour }
