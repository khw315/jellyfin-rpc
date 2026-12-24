package jellyfinrpc

import (
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/khw315/jellyfin-rpc/internal/discordipc"
	"github.com/khw315/jellyfin-rpc/internal/imgproc"
)

const (
	defaultDiscordAppID = "1053747938519679018"
	defaultImageURL     = "https://i.imgur.com/oX6vcds.png"
	liveTVImageURL      = "https://i.imgur.com/XxdHOqm.png"
	pausedImageURL      = "https://i.imgur.com/wlHSvYy.png"
)

// PresenceSender abstracts Discord Rich Presence IPC operations (DIP/ISP).
type PresenceSender interface {
	Connect() error
	Reconnect() error
	SetActivity(activity discordipc.Activity) error
	ClearActivity() error
	Close() error
}

type activitySnapshot struct {
	details    string
	state      string
	largeImage string
	largeText  string
	playKind   PlayTimeKind
	startUnix  int64
}

func (a activitySnapshot) equivalent(b activitySnapshot) bool {
	if a.details != b.details || a.state != b.state || a.largeImage != b.largeImage || a.largeText != b.largeText || a.playKind != b.playKind {
		return false
	}
	if a.playKind == PlayTimePlaying {
		diff := a.startUnix - b.startUnix
		if diff < 0 {
			diff = -diff
		}
		return diff <= 3
	}
	return true
}

// Client coordinates Jellyfin session polling and Discord Rich Presence updates.
type Client struct {
	presence         PresenceSender
	source           SessionSource
	usernames        []string
	blacklistDevices []string
	whitelistDevices []string
	buttons          []Button
	hasButtons       bool
	formatters       map[MediaType]MediaFormatter
	fallbackFmt      MediaFormatter
	blacklist        *Blacklist
	showPaused       bool
	pauseTimeout     time.Duration
	pausedSince      time.Time
	imageHost        ImageHost // nil when images are disabled
	largeImageText   string
	updateVersion    string
	lastSnapshot     *activitySnapshot
	lastImageItemID  string
	lastImageURL     string
	now              func() time.Time
}

// NewClientBuilder returns a ClientBuilder initialized with default options.
func NewClientBuilder() *ClientBuilder {
	defaultRadius := float32(4.0)
	return &ClientBuilder{
		clientID:        defaultDiscordAppID,
		musicSeparator:  "-",
		musicDisplay:    DisplayFormatFromSlice([]string{"genres"}),
		moviesSeparator: "-",
		moviesDisplay:   DisplayFormatFromSlice([]string{"genres"}),
		episodesSep:     "-",
		episodesDisplay: DisplayFormatFromEpisodeOptions(EpisodeDisplayOptions{
			Divider: true,
			Prefix:  true,
			Simple:  false,
		}),
		showPaused:          true,
		processImages:       true,
		imageBackground:     true,
		imageBackgroundBlur: 3.0,
		imageCornerRadius:   &defaultRadius,
	}
}

// Connect establishes the Discord IPC connection.
func (c *Client) Connect() error { return c.presence.Connect() }

// Reconnect re-establishes the Discord IPC connection.
func (c *Client) Reconnect() error {
	c.lastSnapshot = nil
	return c.presence.Reconnect()
}

// Close cleanly closes the Discord IPC connection.
func (c *Client) Close() error { return c.presence.Close() }

// ClearActivity clears any active Discord Rich Presence.
func (c *Client) ClearActivity() error {
	c.lastSnapshot = nil
	c.lastImageItemID = ""
	c.lastImageURL = ""
	c.pausedSince = time.Time{}
	return c.presence.ClearActivity()
}

// Presence returns the underlying PresenceSender (useful for preserving IPC across config reloads).
func (c *Client) Presence() PresenceSender { return c.presence }

// SetUpdateVersion sets a newer available version string (e.g. "2.2.0") to show in Discord hover text.
func (c *Client) SetUpdateVersion(v string) { c.updateVersion = v }

// SetActivity polls Jellyfin via HTTP and updates Discord Rich Presence.
// Returns an empty string when nothing should be displayed (idle or paused with show_paused=false / timeout exceeded).
func (c *Client) SetActivity() (string, error) {
	rawSessions, err := c.source.Sessions()
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrJellyfinRequest, err)
	}
	summary, _, err := c.SetActivityFromSessions(rawSessions)
	return summary, err
}

// SetActivityFromSessions processes a session snapshot (from HTTP polling or WebSocket push)
// and sends SET_ACTIVITY to Discord only when meaningful state has changed.
func (c *Client) SetActivityFromSessions(rawSessions []RawSession) (string, bool, error) {
	session := c.selectActiveSession(rawSessions)
	c.blacklist.EnsureLoaded(c.source)

	if session == nil {
		c.pausedSince = time.Time{}
		c.lastSnapshot = nil
		c.lastImageItemID = ""
		c.lastImageURL = ""
		return "", false, nil
	}
	if session.NowPlayingItem.MediaType == MediaTypeNone {
		return "", false, ErrUnrecognizedMediaType
	}
	if c.blacklist.IsBlocked(&session.NowPlayingItem) {
		c.pausedSince = time.Time{}
		c.lastSnapshot = nil
		c.lastImageItemID = ""
		c.lastImageURL = ""
		return "", false, ErrContentBlacklist
	}

	imgURL := c.resolveImageURL(session)
	assets := &discordipc.Assets{LargeImage: imgURL}

	now := c.now()
	var timestamps *discordipc.Timestamps
	playTime := session.GetTime(now)
	switch playTime.Kind {
	case PlayTimePlaying:
		c.pausedSince = time.Time{}
		start, end := playTime.Start, playTime.End
		timestamps = &discordipc.Timestamps{Start: &start, End: &end}
	case PlayTimePaused:
		if !c.showPaused {
			c.lastSnapshot = nil
			return "", false, nil
		}
		if c.pausedSince.IsZero() {
			c.pausedSince = now
		}
		if c.pauseTimeout > 0 && now.Sub(c.pausedSince) >= c.pauseTimeout {
			c.lastSnapshot = nil
			return "", false, nil
		}
		start := c.pausedSince.Unix()
		timestamps = &discordipc.Timestamps{Start: &start}
		assets.SmallImage = pausedImageURL
		assets.SmallText = "Paused"
	default:
		c.pausedSince = time.Time{}
	}

	formatter, ok := c.formatters[session.NowPlayingItem.MediaType]
	if !ok {
		formatter = c.fallbackFmt
	}
	formatted := formatter.Format(session)

	details := clampDiscordText(formatted.Details)
	state := clampDiscordText(formatted.State)

	imageText := formatted.ImageText
	if imageText == "" {
		if c.largeImageText != "" {
			imageText = c.largeImageText
		} else {
			imageText = "Jellyfin-RPC v" + Version
		}
	}
	if c.updateVersion != "" {
		defaultText := "Jellyfin-RPC v" + Version
		if imageText == defaultText {
			imageText = fmt.Sprintf("%s — Update v%s available", defaultText, c.updateVersion)
		} else {
			imageText = fmt.Sprintf("%s (Update v%s available)", imageText, c.updateVersion)
		}
	}
	assets.LargeText = clampDiscordText(imageText)

	startUnix := playTime.Start
	if timestamps != nil && timestamps.Start != nil {
		startUnix = *timestamps.Start
	}
	snap := activitySnapshot{
		details:    details,
		state:      state,
		largeImage: assets.LargeImage,
		largeText:  assets.LargeText,
		playKind:   playTime.Kind,
		startUnix:  startUnix,
	}
	summary := fmt.Sprintf("%s | %s", details, state)
	if c.lastSnapshot != nil && c.lastSnapshot.equivalent(snap) {
		return summary, false, nil
	}

	statusType := formatted.StatusDisplayType.toIPC()
	act := discordipc.Activity{
		Type:              formatted.ActivityType,
		StatusDisplayType: &statusType,
		Details:           details,
		State:             state,
		Timestamps:        timestamps,
		Assets:            assets,
		Buttons:           c.resolveButtons(session),
	}

	if err := c.presence.SetActivity(act); err != nil {
		return "", false, err
	}
	c.lastSnapshot = &snap
	return summary, true, nil
}

func (c *Client) selectActiveSession(rawSessions []RawSession) *Session {
	slog.Debug("Found sessions", "count", len(rawSessions))

	for _, username := range c.usernames {
		for i := range rawSessions {
			rs := &rawSessions[i]
			if rs.UserName == username && rs.IsValid() && c.isDeviceAllowed(rs) {
				return rs.Build()
			}
		}
	}
	return nil
}

func (c *Client) isDeviceAllowed(rs *RawSession) bool {
	matchesAny := func(list []string) bool {
		for _, entry := range list {
			if strings.EqualFold(rs.DeviceName, entry) || strings.EqualFold(rs.Client, entry) {
				return true
			}
		}
		return false
	}
	if len(c.whitelistDevices) > 0 && !matchesAny(c.whitelistDevices) {
		return false
	}
	if len(c.blacklistDevices) > 0 && matchesAny(c.blacklistDevices) {
		return false
	}
	return true
}

func (c *Client) resolveImageURL(s *Session) string {
	if s.NowPlayingItem.MediaType == MediaTypeLiveTv {
		return liveTVImageURL
	}
	if s.ItemID != "" && s.ItemID == c.lastImageItemID && c.lastImageURL != "" {
		return c.lastImageURL
	}
	resolved := defaultImageURL
	if c.imageHost != nil {
		if u, err := c.imageHost.Resolve(s); err == nil && u != "" {
			resolved = u
		} else if err != nil {
			slog.Debug("Image host failed, using default image", "err", err)
		}
	}
	if s.ItemID != "" {
		c.lastImageItemID = s.ItemID
		c.lastImageURL = resolved
	}
	return resolved
}

func (c *Client) resolveButtons(s *Session) []discordipc.Button {
	extURLs := make([]ExternalUrl, 0, len(s.NowPlayingItem.ExternalUrls))
	for _, eu := range s.NowPlayingItem.ExternalUrls {
		if !strings.HasPrefix(eu.URL, "http://localhost") && !strings.HasPrefix(eu.URL, "https://localhost") {
			extURLs = append(extURLs, eu)
		}
	}

	var result []discordipc.Button
	if c.hasButtons {
		extIdx := 0
		for _, btn := range c.buttons {
			if len(result) == 2 {
				break
			}
			if btn.IsDynamic() {
				if extIdx < len(extURLs) {
					result = append(result, discordipc.Button{Label: extURLs[extIdx].Name, URL: extURLs[extIdx].URL})
					extIdx++
				}
			} else {
				result = append(result, discordipc.Button{Label: btn.Name, URL: btn.URL})
			}
		}
		return result
	}

	for _, eu := range extURLs {
		if len(result) == 2 {
			break
		}
		result = append(result, discordipc.Button{Label: eu.Name, URL: eu.URL})
	}
	return result
}

// ClientBuilder configures and constructs a Client.
type ClientBuilder struct {
	url                 string
	clientID            string
	apiKey              string
	selfSigned          bool
	usernames           []string
	blacklistDevices    []string
	whitelistDevices    []string
	buttons             []Button
	hasButtons          bool
	defaultStatusType   StatusType
	musicSeparator      string
	musicDisplay        DisplayFormat
	musicStatusType     StatusType
	hasMusicStatus      bool
	moviesSeparator     string
	moviesDisplay       DisplayFormat
	moviesStatusType    StatusType
	hasMoviesStatus     bool
	episodesSep         string
	episodesDisplay     DisplayFormat
	episodesStatusType  StatusType
	hasEpisodesStatus   bool
	blacklistMediaTypes []MediaType
	blacklistLibraries  []string
	showPaused          bool
	pauseTimeout        time.Duration
	showImages          bool
	useImgur            bool
	imgurClientID       string
	imgurCachePath      string
	useCatbox           bool
	catboxUserHash      string
	catboxCachePath     string
	useLitterbox        bool
	litterboxCachePath  string
	largeImageText      string
	updateVersion       string
	processImages       bool
	imageSize           *uint32
	imageBackground     bool
	imageBackgroundBlur float32
	imageCornerRadius   *float32

	// Optional injected dependencies (for DIP / testing).
	presence  PresenceSender
	source    SessionSource
	imageHost ImageHost
}

func (b *ClientBuilder) URL(v string) *ClientBuilder                      { b.url = v; return b }
func (b *ClientBuilder) ClientID(v string) *ClientBuilder                 { b.clientID = v; return b }
func (b *ClientBuilder) APIKey(v string) *ClientBuilder                   { b.apiKey = v; return b }
func (b *ClientBuilder) SelfSigned(v bool) *ClientBuilder                 { b.selfSigned = v; return b }
func (b *ClientBuilder) Usernames(v []string) *ClientBuilder              { b.usernames = v; return b }
func (b *ClientBuilder) Username(v string) *ClientBuilder                 { b.usernames = []string{v}; return b }
func (b *ClientBuilder) BlacklistDevices(v []string) *ClientBuilder       { b.blacklistDevices = v; return b }
func (b *ClientBuilder) WhitelistDevices(v []string) *ClientBuilder       { b.whitelistDevices = v; return b }
func (b *ClientBuilder) Buttons(v []Button) *ClientBuilder                { b.buttons = v; b.hasButtons = true; return b }
func (b *ClientBuilder) DefaultStatusType(v StatusType) *ClientBuilder    { b.defaultStatusType = v; return b }
func (b *ClientBuilder) MusicSeparator(v string) *ClientBuilder           { b.musicSeparator = v; return b }
func (b *ClientBuilder) MusicDisplay(v DisplayFormat) *ClientBuilder      { b.musicDisplay = v; return b }
func (b *ClientBuilder) MusicStatusType(v StatusType) *ClientBuilder      { b.musicStatusType = v; b.hasMusicStatus = true; return b }
func (b *ClientBuilder) MoviesSeparator(v string) *ClientBuilder          { b.moviesSeparator = v; return b }
func (b *ClientBuilder) MoviesDisplay(v DisplayFormat) *ClientBuilder     { b.moviesDisplay = v; return b }
func (b *ClientBuilder) MoviesStatusType(v StatusType) *ClientBuilder     { b.moviesStatusType = v; b.hasMoviesStatus = true; return b }
func (b *ClientBuilder) EpisodesSeparator(v string) *ClientBuilder        { b.episodesSep = v; return b }
func (b *ClientBuilder) EpisodesDisplay(v DisplayFormat) *ClientBuilder   { b.episodesDisplay = v; return b }
func (b *ClientBuilder) EpisodesStatusType(v StatusType) *ClientBuilder   { b.episodesStatusType = v; b.hasEpisodesStatus = true; return b }
func (b *ClientBuilder) BlacklistMediaTypes(v []MediaType) *ClientBuilder { b.blacklistMediaTypes = v; return b }
func (b *ClientBuilder) BlacklistLibraries(v []string) *ClientBuilder     { b.blacklistLibraries = v; return b }
func (b *ClientBuilder) ShowPaused(v bool) *ClientBuilder                 { b.showPaused = v; return b }
func (b *ClientBuilder) PauseTimeout(v time.Duration) *ClientBuilder      { b.pauseTimeout = v; return b }
func (b *ClientBuilder) ShowImages(v bool) *ClientBuilder                 { b.showImages = v; return b }
func (b *ClientBuilder) UseImgur(v bool) *ClientBuilder                   { b.useImgur = v; return b }
func (b *ClientBuilder) ImgurClientID(v string) *ClientBuilder            { b.imgurClientID = v; return b }
func (b *ClientBuilder) ImgurURLsPath(v string) *ClientBuilder            { b.imgurCachePath = v; return b }
func (b *ClientBuilder) UseCatbox(v bool) *ClientBuilder                  { b.useCatbox = v; return b }
func (b *ClientBuilder) CatboxUserHash(v string) *ClientBuilder           { b.catboxUserHash = v; return b }
func (b *ClientBuilder) CatboxURLsPath(v string) *ClientBuilder           { b.catboxCachePath = v; return b }
func (b *ClientBuilder) UseLitterbox(v bool) *ClientBuilder               { b.useLitterbox = v; return b }
func (b *ClientBuilder) LitterboxURLsPath(v string) *ClientBuilder        { b.litterboxCachePath = v; return b }
func (b *ClientBuilder) ProcessImages(v bool) *ClientBuilder              { b.processImages = v; return b }
func (b *ClientBuilder) ImageSize(v *uint32) *ClientBuilder               { b.imageSize = v; return b }
func (b *ClientBuilder) ImageBackground(v bool) *ClientBuilder            { b.imageBackground = v; return b }
func (b *ClientBuilder) ImageBackgroundBlur(v float32) *ClientBuilder     { b.imageBackgroundBlur = v; return b }
func (b *ClientBuilder) ImageCornerRadius(v *float32) *ClientBuilder      { b.imageCornerRadius = v; return b }
func (b *ClientBuilder) LargeImageText(v string) *ClientBuilder           { b.largeImageText = v; return b }
func (b *ClientBuilder) UpdateVersion(v string) *ClientBuilder            { b.updateVersion = v; return b }
func (b *ClientBuilder) WithPresence(p PresenceSender) *ClientBuilder     { b.presence = p; return b }
func (b *ClientBuilder) WithSource(s SessionSource) *ClientBuilder        { b.source = s; return b }
func (b *ClientBuilder) WithImageHost(h ImageHost) *ClientBuilder         { b.imageHost = h; return b }

// Build validates options and constructs a ready-to-connect Client.
func (b *ClientBuilder) Build() (*Client, error) {
	if b.source == nil && (b.url == "" || len(b.usernames) == 0 || b.apiKey == "") {
		return nil, ErrMissingRequiredValues
	}
	if len(b.usernames) == 0 {
		return nil, ErrMissingRequiredValues
	}

	source := b.source
	if source == nil {
		var err error
		source, err = NewJellyfinHTTPClient(b.url, b.apiKey, b.selfSigned)
		if err != nil {
			return nil, err
		}
	}

	presence := b.presence
	if presence == nil {
		presence = discordipc.NewClient(b.clientID)
	}

	host := b.imageHost
	if host == nil && b.showImages {
		var proc *imgproc.Processor
		if b.processImages {
			proc = imgproc.NewProcessor(imgproc.Options{
				Size:           b.imageSize,
				Background:     b.imageBackground,
				BackgroundBlur: b.imageBackgroundBlur,
				CornerRadius:   b.imageCornerRadius,
			})
		}
		switch {
		case b.useImgur:
			host = &ImgurHost{
				Source:    source,
				ClientID:  b.imgurClientID,
				CachePath: b.imgurCachePath,
				Processor: proc,
			}
		case b.useCatbox:
			host = &CatboxHost{
				Source:    source,
				UserHash:  b.catboxUserHash,
				CachePath: b.catboxCachePath,
				Processor: proc,
			}
		case b.useLitterbox:
			host = &LitterboxHost{
				Source:    source,
				CachePath: b.litterboxCachePath,
				Processor: proc,
			}
		default:
			host = &DirectImageHost{Source: source}
		}
	}

	musicStatus := b.defaultStatusType
	if b.hasMusicStatus {
		musicStatus = b.musicStatusType
	}
	moviesStatus := b.defaultStatusType
	if b.hasMoviesStatus {
		moviesStatus = b.moviesStatusType
	}
	episodesStatus := b.defaultStatusType
	if b.hasEpisodesStatus {
		episodesStatus = b.episodesStatusType
	}

	formatters := map[MediaType]MediaFormatter{
		MediaTypeMusic: MusicFormatter{Opts: DisplayOptions{
			Separator: b.musicSeparator, Display: b.musicDisplay, StatusDisplayType: musicStatus,
		}},
		MediaTypeMovie: MovieFormatter{Opts: DisplayOptions{
			Separator: b.moviesSeparator, Display: b.moviesDisplay, StatusDisplayType: moviesStatus,
		}},
		MediaTypeEpisode: EpisodeFormatter{Opts: DisplayOptions{
			Separator: b.episodesSep, Display: b.episodesDisplay, StatusDisplayType: episodesStatus,
		}},
		MediaTypeBook:      BookFormatter{StatusDisplayType: b.defaultStatusType},
		MediaTypeAudioBook: AudioBookFormatter{StatusDisplayType: b.defaultStatusType},
		MediaTypeLiveTv:    LiveTVFormatter{StatusDisplayType: b.defaultStatusType},
	}

	return &Client{
		presence:         presence,
		source:           source,
		usernames:        b.usernames,
		blacklistDevices: b.blacklistDevices,
		whitelistDevices: b.whitelistDevices,
		buttons:          b.buttons,
		hasButtons:       b.hasButtons,
		formatters:       formatters,
		fallbackFmt:      DefaultFormatter{StatusDisplayType: b.defaultStatusType},
		blacklist:        NewBlacklist(b.blacklistMediaTypes, b.blacklistLibraries),
		showPaused:       b.showPaused,
		pauseTimeout:     b.pauseTimeout,
		imageHost:        host,
		largeImageText:   b.largeImageText,
		updateVersion:    b.updateVersion,
		now:              time.Now,
	}, nil
}
