//go:build !windows

package discordipc

import (
	"net"
	"path/filepath"
	"testing"
)

func TestOpenSocketAndCandidateDirsUnix(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", tmpDir)
	t.Setenv("TMPDIR", tmpDir)
	t.Setenv("TMP", "")
	t.Setenv("TEMP", "")

	dirs := candidateDirs()
	if len(dirs) < 2 || dirs[0] != tmpDir {
		t.Fatalf("unexpected candidateDirs: %v", dirs)
	}

	sockPath := filepath.Join(tmpDir, "discord-ipc-0")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("net.Listen unix: %v", err)
	}
	defer func() { _ = ln.Close() }()

	go func() {
		if c, err := ln.Accept(); err == nil {
			_ = c.Close()
		}
	}()

	conn, err := openSocket()
	if err != nil {
		t.Fatalf("openSocket() failed: %v", err)
	}
	_ = conn.Close()
}
