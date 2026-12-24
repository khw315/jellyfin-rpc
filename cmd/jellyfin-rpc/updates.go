//go:build !noupdates

package main

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/khw315/jellyfin-rpc/pkg/jellyfinrpc"
)

var (
	latestReleaseURL = "https://github.com/khw315/jellyfin-rpc/releases/latest"
	releaseTagPrefix = "https://github.com/khw315/jellyfin-rpc/releases/tag/"
)

// isNewerVersion reports whether SemVer latest is strictly greater than current.
func isNewerVersion(latest, current string) bool {
	lParts, lOK := parseSemVer(latest)
	cParts, cOK := parseSemVer(current)
	if !lOK || !cOK {
		return false
	}
	for i := range 3 {
		if lParts[i] != cParts[i] {
			return lParts[i] > cParts[i]
		}
	}
	return false
}

func parseSemVer(v string) ([3]int, bool) {
	var out [3]int
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// checkLatestVersion returns the newer release version string (without leading "v")
// if GitHub's latest release is newer than jellyfinrpc.Version, or "" otherwise.
func checkLatestVersion(lastNotified string) string {
	current := jellyfinrpc.Version
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(latestReleaseURL)
	if err != nil {
		return ""
	}
	defer func() { _ = resp.Body.Close() }()

	finalURL := resp.Request.URL.String()
	if !strings.HasPrefix(finalURL, releaseTagPrefix) {
		return ""
	}
	latest := strings.TrimPrefix(strings.TrimPrefix(finalURL, releaseTagPrefix), "v")
	if !isNewerVersion(latest, current) {
		return ""
	}
	if latest != lastNotified {
		slog.Warn("You are not running the latest version of Jellyfin-RPC", "current", "v"+current, "latest", "v"+latest)
		slog.Warn("A newer version can be found at " + latestReleaseURL)
		slog.Warn("This can be safely ignored if you are running a prerelease version")
	}
	return latest
}
