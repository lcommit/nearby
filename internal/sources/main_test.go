package sources

import (
	"os"
	"testing"
)

// TestMain keeps the tests off the real data folder: refusals and the
// day's counts go to a temporary one.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "nearby-sources-test")
	if err != nil {
		panic(err)
	}
	os.Setenv("NEARBY_DATA", dir)
	os.Setenv("NEARBY_NET_DIR", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
