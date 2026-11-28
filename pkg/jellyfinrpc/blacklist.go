package jellyfinrpc

import (
	"log/slog"
	"slices"
	"strings"
	"time"
)

const blacklistCacheTTL = time.Hour

// Blacklist filters Jellyfin items by media type and library folder path (with 1h TTL cache).
type Blacklist struct {
	mediaTypes   []MediaType
	libraryNames []string
	folders      []VirtualFolder
	initialized  bool
	initTime     time.Time
	now          func() time.Time
}

// NewBlacklist creates a Blacklist for the given media types and library names.
func NewBlacklist(mediaTypes []MediaType, libraryNames []string) *Blacklist {
	return &Blacklist{
		mediaTypes:   mediaTypes,
		libraryNames: libraryNames,
		now:          time.Now,
	}
}

// EnsureLoaded initializes or refreshes the virtual folder cache after 1 hour.
func (b *Blacklist) EnsureLoaded(source SessionSource) {
	if len(b.libraryNames) == 0 {
		return
	}
	if b.initialized && b.now().Sub(b.initTime) <= blacklistCacheTTL {
		return
	}
	if b.initialized {
		slog.Debug("reloading blacklist after cache expiration")
	}
	folders, err := source.VirtualFolders()
	if err != nil {
		slog.Warn("Failed to initialize blacklist", "err", err)
		b.initialized = false
		return
	}
	filtered := make([]VirtualFolder, 0, len(b.libraryNames))
	for _, vf := range folders {
		if slices.Contains(b.libraryNames, vf.Name) {
			filtered = append(filtered, vf)
		}
	}
	b.folders = filtered
	b.initTime = b.now()
	b.initialized = true
}

// IsBlocked reports whether item matches any blacklisted media type or library path.
func (b *Blacklist) IsBlocked(item *NowPlayingItem) bool {
	if slices.Contains(b.mediaTypes, item.MediaType) {
		return true
	}
	if !b.initialized || item.Path == "" {
		return false
	}
	for _, vf := range b.folders {
		for _, loc := range vf.Locations {
			if strings.HasPrefix(item.Path, loc) {
				return true
			}
		}
	}
	return false
}
