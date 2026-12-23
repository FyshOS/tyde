package ui

import (
	"os"
	"path/filepath"
	"testing"

	"fyshos.com/tyde/modules/rpc"
)

// TestMain disables the package's background goroutines for tests, and keeps a
// test desktop's command socket out of the session's runtime directory.
func TestMain(m *testing.M) {
	runAsync = func(f func()) { f() }
	startClock = func(*widgetPanel) {}

	dir, err := os.MkdirTemp("", "tyde-ui-test")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv(rpc.SocketEnv, filepath.Join(dir, "tyde.sock"))

	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
