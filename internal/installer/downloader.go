package installer

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// Downloader abstracts file downloads (ISP / DIP).
type Downloader interface {
	Download(url, dest string, executable bool) error
}

// HTTPDownloader downloads files atomically using net/http and handles Windows
// in-use executable replacement via a .old rename-swap.
type HTTPDownloader struct {
	Client *http.Client
	Out    io.Writer
}

func (d *HTTPDownloader) Download(url, dest string, executable bool) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	oldPath := dest + ".old"
	_ = os.Remove(oldPath)

	if d.Out != nil {
		_, _ = fmt.Fprintf(d.Out, "Downloading %s -> %s\n", url, dest)
	}

	client := d.Client
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "jellyfin-rpc-installer")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("download %s failed: HTTP %d", url, resp.StatusCode)
	}

	tmp := dest + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if executable {
		_ = os.Chmod(tmp, 0o700)
	}

	// On Windows, a currently running binary cannot be overwritten directly,
	// but it CAN be renamed to .old before moving the new binary into place.
	if runtime.GOOS == "windows" {
		if _, err := os.Stat(dest); err == nil {
			if err := os.Rename(dest, oldPath); err != nil {
				_ = os.Remove(tmp)
				return fmt.Errorf("move existing binary aside: %w", err)
			}
		}
	}
	if err := os.Rename(tmp, dest); err != nil {
		if runtime.GOOS == "windows" {
			_ = os.Rename(oldPath, dest)
		}
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
