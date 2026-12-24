package jellyfinrpc

import (
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"strings"
	"time"

	"github.com/khw315/jellyfin-rpc/internal/discordipc"
)

// Version is the current Jellyfin-RPC version.
// Release builds inject it via -ldflags "-X github.com/khw315/jellyfin-rpc/pkg/jellyfinrpc.Version=X.Y.Z";
// otherwise init() resolves it from Go module build info (e.g. go install ...@vX.Y.Z) or falls back to "dev".
var Version = "dev"

func init() {
	if info, ok := debug.ReadBuildInfo(); ok {
		Version = resolveBuildVersion(Version, info.Main.Version)
	}
}

func resolveBuildVersion(current, modVersion string) string {
	if current != "" && current != "dev" {
		return current
	}
	if modVersion != "" && modVersion != "(devel)" {
		return strings.TrimPrefix(modVersion, "v")
	}
	return "dev"
}

// Sentinel errors matching the original Jellyfin-RPC error taxonomy.
var (
	ErrUnrecognizedMediaType = errors.New("unrecognized media type")
	ErrContentBlacklist      = errors.New("content is blacklisted")
	ErrMissingRequiredValues = errors.New("missing required values to build client")
	ErrNoImage               = errors.New("media does not have an image")
	ErrJellyfinRequest       = errors.New("jellyfin request failed")
)

// MediaType represents the type of currently playing Jellyfin content.
type MediaType string

const (
	MediaTypeMovie     MediaType = "Movie"
	MediaTypeEpisode   MediaType = "Episode"
	MediaTypeLiveTv    MediaType = "LiveTv"
	MediaTypeMusic     MediaType = "Music"
	MediaTypeBook      MediaType = "Book"
	MediaTypeAudioBook MediaType = "AudioBook"
	MediaTypeNone      MediaType = "None"
)

// ParseMediaType parses a case-insensitive media type string.
func ParseMediaType(s string) MediaType {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "episode":
		return MediaTypeEpisode
	case "movie":
		return MediaTypeMovie
	case "music", "audio":
		return MediaTypeMusic
	case "livetv", "tvchannel":
		return MediaTypeLiveTv
	case "book":
		return MediaTypeBook
	case "audiobook":
		return MediaTypeAudioBook
	default:
		return MediaTypeNone
	}
}

func (m *MediaType) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*m = ParseMediaType(raw)
	return nil
}

// StatusType controls which field Discord displays in the user's status bar.
type StatusType int

const (
	StatusTypeName StatusType = iota
	StatusTypeState
	StatusTypeDetails
)

// ParseStatusType parses "name", "state", or "details".
func ParseStatusType(s string) (StatusType, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "name":
		return StatusTypeName, nil
	case "state":
		return StatusTypeState, nil
	case "details":
		return StatusTypeDetails, nil
	default:
		return StatusTypeName, fmt.Errorf("invalid status_display_type: %q", s)
	}
}

func (s StatusType) toIPC() discordipc.StatusDisplayType {
	switch s {
	case StatusTypeState:
		return discordipc.StatusDisplayState
	case StatusTypeDetails:
		return discordipc.StatusDisplayDetails
	default:
		return discordipc.StatusDisplayName
	}
}

// Button represents a Discord Rich Presence button (or "dynamic" placeholder).
type Button struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// IsDynamic reports whether the button should be populated from Jellyfin ExternalUrls.
func (b Button) IsDynamic() bool {
	return b.Name == "dynamic" && b.URL == "dynamic"
}

// DisplayFormat holds customizable template strings for Discord activity lines.
type DisplayFormat struct {
	DetailsText *string `json:"details_text,omitempty"`
	StateText   *string `json:"state_text,omitempty"`
	ImageText   *string `json:"image_text,omitempty"`
}

// DisplayFormatFromSlice converts legacy []string display config into a DisplayFormat.
func DisplayFormatFromSlice(items []string) DisplayFormat {
	details := "{__default}"
	image := "Jellyfin-RPC v{version}"
	state := "{__default}"

	if len(items) > 0 {
		parts := make([]string, 0, len(items))
		for _, item := range items {
			parts = append(parts, "{"+strings.TrimSpace(item)+"}")
		}
		state += strings.Join(parts, " {sep} ")
	}
	return DisplayFormat{
		DetailsText: &details,
		StateText:   &state,
		ImageText:   &image,
	}
}

// DisplayFormatFromCSV converts legacy comma-separated display config into a DisplayFormat.
func DisplayFormatFromCSV(csv string) DisplayFormat {
	return DisplayFormatFromSlice(strings.Split(csv, ","))
}

// EpisodeDisplayOptions holds legacy episode formatting toggles.
type EpisodeDisplayOptions struct {
	Divider bool
	Prefix  bool
	Simple  bool
}

// DisplayFormatFromEpisodeOptions converts legacy episode toggles into a DisplayFormat.
func DisplayFormatFromEpisodeOptions(opts EpisodeDisplayOptions) DisplayFormat {
	details := "{show-title}"
	image := "Jellyfin-RPC v{version}"

	seasonTag, episodeTag := "S{season}", "E{episode}"
	if opts.Prefix {
		seasonTag, episodeTag = "S{season-padded}", "E{episode-padded}"
	}
	divider := ""
	if opts.Divider {
		divider = " - "
	}
	state := seasonTag + divider + episodeTag
	if !opts.Simple {
		state += " {title}"
	}
	return DisplayFormat{
		DetailsText: &details,
		StateText:   &state,
		ImageText:   &image,
	}
}

// RawSession mirrors a single item returned by Jellyfin's GET /Sessions endpoint.
type RawSession struct {
	UserName       string          `json:"UserName"`
	DeviceName     string          `json:"DeviceName"`
	Client         string          `json:"Client"`
	NowPlayingItem *NowPlayingItem `json:"NowPlayingItem"`
	PlayState      *PlayState      `json:"PlayState"`
}

// IsValid reports whether the session is actively playing a non-ThemeSong item.
func (r *RawSession) IsValid() bool {
	if r.NowPlayingItem == nil || r.PlayState == nil {
		return false
	}
	return r.NowPlayingItem.ExtraType != "ThemeSong"
}

// Build constructs a validated Session with resolved ItemID.
func (r *RawSession) Build() *Session {
	item := *r.NowPlayingItem
	id := item.ID
	switch item.MediaType {
	case MediaTypeEpisode:
		if item.SeriesID != "" {
			id = item.SeriesID
		}
	case MediaTypeMusic:
		if item.AlbumID != "" {
			id = item.AlbumID
		}
	}
	return &Session{
		NowPlayingItem: item,
		PlayState:      *r.PlayState,
		ItemID:         id,
	}
}

// Session is a validated Jellyfin playback session.
type Session struct {
	NowPlayingItem NowPlayingItem
	PlayState      PlayState
	ItemID         string
}

// FormatArtists joins artists with commas and a final "and".
func (s *Session) FormatArtists() string {
	artists := s.NowPlayingItem.Artists
	if len(artists) == 0 {
		return ""
	}
	var b strings.Builder
	for i, a := range artists {
		switch {
		case i == 0:
			b.WriteString(a)
		case i == len(artists)-1:
			b.WriteString(" and ")
			b.WriteString(a)
		default:
			b.WriteString(", ")
			b.WriteString(a)
		}
	}
	return b.String()
}

// PlayTimeKind classifies playback timestamp availability.
type PlayTimeKind int

const (
	PlayTimeNone PlayTimeKind = iota
	PlayTimePaused
	PlayTimePlaying
)

// PlayTime holds computed Unix timestamps (seconds) for Discord activity.
type PlayTime struct {
	Kind  PlayTimeKind
	Start int64
	End   int64
}

// GetTime calculates Discord start/end timestamps relative to now.
func (s *Session) GetTime(now time.Time) PlayTime {
	if s.NowPlayingItem.MediaType == MediaTypeBook || s.NowPlayingItem.MediaType == MediaTypeLiveTv {
		return PlayTime{Kind: PlayTimeNone}
	}
	if s.PlayState.IsPaused || s.PlayState.PositionTicks == nil || s.NowPlayingItem.RunTimeTicks == nil {
		return PlayTime{Kind: PlayTimePaused}
	}
	const ticksPerSecond = int64(10_000_000)
	posSec := *s.PlayState.PositionTicks / ticksPerSecond
	runSec := *s.NowPlayingItem.RunTimeTicks / ticksPerSecond
	unixNow := now.Unix()
	return PlayTime{
		Kind:  PlayTimePlaying,
		Start: unixNow - posSec,
		End:   unixNow + (runSec - posSec),
	}
}

// NowPlayingItem mirrors Jellyfin's NowPlayingItem JSON object.
type NowPlayingItem struct {
	Name              string        `json:"Name"`
	MediaType         MediaType     `json:"Type"`
	ID                string        `json:"Id"`
	RunTimeTicks      *int64        `json:"RunTimeTicks"`
	ProductionYear    *int64        `json:"ProductionYear"`
	Genres            []string      `json:"Genres"`
	ExternalUrls      []ExternalUrl `json:"ExternalUrls"`
	CriticRating      *int64        `json:"CriticRating"`
	CommunityRating   *float64      `json:"CommunityRating"`
	OriginalTitle     string        `json:"OriginalTitle"`
	Path              string        `json:"Path"`
	ParentIndexNumber *int32        `json:"ParentIndexNumber"`
	IndexNumber       *int32        `json:"IndexNumber"`
	IndexNumberEnd    *int32        `json:"IndexNumberEnd"`
	SeriesName        string        `json:"SeriesName"`
	SeriesID          string        `json:"SeriesId"`
	SeriesStudio      string        `json:"SeriesStudio"`
	Artists           []string      `json:"Artists"`
	ExtraType         string        `json:"ExtraType"`
	AlbumID           string        `json:"AlbumId"`
	Album             string        `json:"Album"`
}

// ExternalUrl mirrors Jellyfin's ExternalUrl JSON object.
type ExternalUrl struct {
	Name string `json:"Name"`
	URL  string `json:"Url"`
}

// PlayState mirrors Jellyfin's PlayState JSON object.
type PlayState struct {
	IsPaused      bool   `json:"IsPaused"`
	PositionTicks *int64 `json:"PositionTicks"`
}

// VirtualFolder mirrors Jellyfin's Library/VirtualFolders JSON object.
type VirtualFolder struct {
	Name      string   `json:"Name"`
	Locations []string `json:"Locations"`
}

// DisplayOptions bundles per-media-type display settings.
type DisplayOptions struct {
	Separator         string
	Display           DisplayFormat
	StatusDisplayType StatusType
}
