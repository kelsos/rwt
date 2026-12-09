package cli

import (
	"fmt"
	"os"
	"testing"
)

// TestMain points the dev:web instance dir at an empty temp dir, so commands
// that read it (ls, doctor) never see the developer's real instances. Tests
// that need instances set ROTKI_DEV_INSTANCES_DIR themselves.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "rwt-instances-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("ROTKI_DEV_INSTANCES_DIR", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
