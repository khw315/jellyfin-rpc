//go:build !noupdates

package main

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/khw315/jellyfin-rpc/pkg/jellyfinrpc"
)

const (
	latestReleaseURL = "https://github.com/khw315/jellyfin-rpc/releases/latest"
	releaseTagPrefix = "https://github.com/khw315/jellyfin-rpc/releases/tag/"
)

func checkForUpdates() {
	current := jellyfinrpc.Version
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(latestReleaseURL)
	if err != nil {
		return
	}
	defer resp.Body.Close()

	finalURL := resp.Request.URL.String()
	if !strings.HasPrefix(finalURL, releaseTagPrefix) {
		return
	}
	latest := strings.TrimPrefix(strings.TrimPrefix(finalURL, releaseTagPrefix), "v")
	if latest != "" && latest != current {
		slog.Warn("You are not running the latest version of Jellyfin-RPC", "current", "v"+current, "latest", "v"+latest)
		slog.Warn("A newer version can be found at " + latestReleaseURL)
		slog.Warn("This can be safely ignored if you are running a prerelease version")
	}
}
