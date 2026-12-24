//go:build windows

package discordipc

import (
	"fmt"
	"io"
	"os"
)

// ponytail: os.OpenFile on named pipe avoids external winio dep; swap to go-winio if pipe read timeouts are ever needed.
func openSocket() (io.ReadWriteCloser, error) {
	var lastErr error
	for i := range 10 {
		pipePath := fmt.Sprintf(`\\.\pipe\discord-ipc-%d`, i)
		f, err := os.OpenFile(pipePath, os.O_RDWR, 0)
		if err == nil {
			return f, nil
		}
		lastErr = err
	}
	return nil, fmt.Errorf("could not connect to any discord-ipc pipe (0..9): %w", lastErr)
}
