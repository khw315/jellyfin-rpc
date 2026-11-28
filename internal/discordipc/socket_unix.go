//go:build !windows

package discordipc

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"
)

func openSocket() (io.ReadWriteCloser, error) {
	dirs := candidateDirs()
	subDirs := []string{
		"",
		"app/com.discordapp.Discord",
		"snap.discord",
		"snap.discord-canary",
		"snap.discord-ptb",
	}

	var lastErr error
	for _, base := range dirs {
		for _, sub := range subDirs {
			for i := range 10 {
				sockPath := filepath.Join(base, sub, fmt.Sprintf("discord-ipc-%d", i))
				conn, err := net.DialTimeout("unix", sockPath, 2*time.Second)
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
		}
	}
	return nil, fmt.Errorf("could not connect to any discord-ipc socket: %w", lastErr)
}

func candidateDirs() []string {
	seen := make(map[string]struct{})
	var dirs []string
	for _, key := range []string{"XDG_RUNTIME_DIR", "TMPDIR", "TMP", "TEMP"} {
		if v := os.Getenv(key); v != "" {
			if _, ok := seen[v]; !ok {
				seen[v] = struct{}{}
				dirs = append(dirs, v)
			}
		}
	}
	if _, ok := seen["/tmp"]; !ok {
		dirs = append(dirs, "/tmp")
	}
	return dirs
}
