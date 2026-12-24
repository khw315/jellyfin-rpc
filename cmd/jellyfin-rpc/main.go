package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/khw315/jellyfin-rpc/internal/discordipc"
	"github.com/khw315/jellyfin-rpc/pkg/jellyfinrpc"
)

type cliArgs struct {
	configPath  string
	imageURLs   string
	waitTime    int
	logLevel    string
	showVersion bool
	checkMode   bool
}

func parseArgs() cliArgs {
	return parseArgsFrom(os.Args[1:])
}

func parseArgsFrom(raw []string) cliArgs {
	var a cliArgs
	fs := flag.NewFlagSet("jellyfin-rpc", flag.ContinueOnError)
	fs.StringVar(&a.configPath, "c", "", "Path to the config file")
	fs.StringVar(&a.configPath, "config", "", "Path to the config file")
	fs.StringVar(&a.imageURLs, "i", "", "Path to image urls file for imgur/catbox/litterbox")
	fs.StringVar(&a.imageURLs, "image-urls-file", "", "Path to image urls file for imgur/catbox/litterbox")
	fs.IntVar(&a.waitTime, "t", 7, "Time to wait between loops in seconds")
	fs.IntVar(&a.waitTime, "wait-time", 7, "Time to wait between loops in seconds")
	fs.StringVar(&a.logLevel, "v", "info", "Sets the log level to one of: trace, debug, info, warn, error, off")
	fs.StringVar(&a.logLevel, "log-level", "info", "Sets the log level to one of: trace, debug, info, warn, error, off")
	fs.BoolVar(&a.showVersion, "V", false, "Print version")
	fs.BoolVar(&a.showVersion, "version", false, "Print version")
	fs.BoolVar(&a.checkMode, "check", false, "Verify config, Jellyfin API, and Discord IPC then exit")
	_ = fs.Parse(raw)
	return a
}

func initLogger(flagLevel string) {
	lvlStr := flagLevel
	if env := os.Getenv("JELLYFIN_RPC_LOG"); env != "" {
		lvlStr = env
	} else if env := os.Getenv("RUST_LOG"); env != "" {
		lvlStr = env
	}

	var level slog.Level
	var out io.Writer = os.Stdout
	switch strings.ToLower(strings.TrimSpace(lvlStr)) {
	case "trace", "debug":
		level = slog.LevelDebug
	case "warn", "warning":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	case "off":
		out = io.Discard
	default:
		level = slog.LevelInfo
	}

	handler := slog.NewTextHandler(out, &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				return slog.String(slog.TimeKey, a.Value.Time().Format("2006-01-02 15:04:05"))
			}
			return a
		},
	})
	slog.SetDefault(slog.New(handler))
}

func retryWithBackoff(ctx context.Context, action string, fn func() error) error {
	delay := time.Second
	const maxDelay = 60 * time.Second
	for attempt := 1; ; attempt++ {
		err := fn()
		if err == nil {
			return nil
		}
		if attempt == 1 {
			slog.Warn(fmt.Sprintf("Unable to %s; retrying in background", action), "err", err)
		} else {
			slog.Debug(fmt.Sprintf("Retry %d to %s failed", attempt, action), "err", err, "retry_in", delay)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		delay = min(delay*2, maxDelay)
	}
}

func appIDOf(conf Config) string {
	if conf.Discord.ApplicationID != nil && *conf.Discord.ApplicationID != "" {
		return *conf.Discord.ApplicationID
	}
	return "1053747938519679018"
}

func buildClient(conf Config, urlsPath string, existingPresence jellyfinrpc.PresenceSender, updateVersion string) (*jellyfinrpc.Client, error) {
	builder := jellyfinrpc.NewClientBuilder().
		APIKey(conf.Jellyfin.APIKey).
		URL(conf.Jellyfin.URL).
		Usernames(conf.Jellyfin.Usernames).
		SelfSigned(conf.Jellyfin.SelfSignedCert).
		ShowPaused(conf.Discord.ShowPaused).
		PauseTimeout(time.Duration(conf.Discord.PauseTimeout) * time.Second).
		ShowImages(conf.Images.EnableImages).
		UseImgur(conf.Images.ImgurImages).
		UseCatbox(conf.Images.CatboxImages).
		UseLitterbox(conf.Images.LitterboxImages).
		ProcessImages(conf.Images.ProcessImages).
		ImageSize(conf.Images.Size).
		ImageBackground(conf.Images.Bg).
		ImageBackgroundBlur(conf.Images.BgBlur).
		ImageCornerRadius(conf.Images.CornerRadius).
		LargeImageText("Jellyfin-RPC v" + jellyfinrpc.Version).
		UpdateVersion(updateVersion).
		ImgurURLsPath(urlsPath).
		CatboxURLsPath(urlsPath).
		LitterboxURLsPath(urlsPath)

	if existingPresence != nil {
		builder.WithPresence(existingPresence)
	}
	if conf.Discord.StatusDisplayType != nil {
		builder.DefaultStatusType(*conf.Discord.StatusDisplayType)
	}
	if conf.Jellyfin.Music.Display != nil {
		builder.MusicDisplay(*conf.Jellyfin.Music.Display)
	}
	if conf.Jellyfin.Music.Separator != nil {
		builder.MusicSeparator(*conf.Jellyfin.Music.Separator)
	}
	if conf.Jellyfin.Music.StatusDisplayType != nil {
		builder.MusicStatusType(*conf.Jellyfin.Music.StatusDisplayType)
	}

	if conf.Jellyfin.Movies.Display != nil {
		builder.MoviesDisplay(*conf.Jellyfin.Movies.Display)
	}
	if conf.Jellyfin.Movies.Separator != nil {
		builder.MoviesSeparator(*conf.Jellyfin.Movies.Separator)
	}
	if conf.Jellyfin.Movies.StatusDisplayType != nil {
		builder.MoviesStatusType(*conf.Jellyfin.Movies.StatusDisplayType)
	}

	if conf.Jellyfin.Episodes.Display != nil {
		builder.EpisodesDisplay(*conf.Jellyfin.Episodes.Display)
	} else {
		builder.EpisodesDisplay(jellyfinrpc.DisplayFormatFromEpisodeOptions(jellyfinrpc.EpisodeDisplayOptions{
			Divider: conf.Jellyfin.AddDivider,
			Prefix:  conf.Jellyfin.AppendPrefix,
			Simple:  conf.Jellyfin.ShowSimple,
		}))
	}
	if conf.Jellyfin.Episodes.Separator != nil {
		builder.EpisodesSeparator(*conf.Jellyfin.Episodes.Separator)
	}
	if conf.Jellyfin.Episodes.StatusDisplayType != nil {
		builder.EpisodesStatusType(*conf.Jellyfin.Episodes.StatusDisplayType)
	}

	if len(conf.Jellyfin.Blacklist.MediaTypes) > 0 {
		builder.BlacklistMediaTypes(conf.Jellyfin.Blacklist.MediaTypes)
	}
	if len(conf.Jellyfin.Blacklist.Libraries) > 0 {
		builder.BlacklistLibraries(conf.Jellyfin.Blacklist.Libraries)
	}
	if len(conf.Jellyfin.Blacklist.Devices) > 0 {
		builder.BlacklistDevices(conf.Jellyfin.Blacklist.Devices)
	}
	if len(conf.Jellyfin.WhitelistDevices) > 0 {
		builder.WhitelistDevices(conf.Jellyfin.WhitelistDevices)
	}
	if conf.Discord.ApplicationID != nil {
		builder.ClientID(*conf.Discord.ApplicationID)
	}
	if conf.Discord.HasButtons {
		builder.Buttons(conf.Discord.Buttons)
	}
	if conf.Imgur.ClientID != nil {
		builder.ImgurClientID(*conf.Imgur.ClientID)
	}
	if conf.Catbox.UserHash != nil {
		builder.CatboxUserHash(*conf.Catbox.UserHash)
	}

	return builder.Build()
}

func runCheck(confPath string) int {
	failed := false
	conf, err := LoadConfig(confPath)
	if err != nil {
		fmt.Printf("[FAIL] Config (%s): %v\n", confPath, err)
		return 1
	}
	fmt.Printf("[OK]   Config loaded (%s) — users: %v\n", confPath, conf.Jellyfin.Usernames)

	jf, err := jellyfinrpc.NewJellyfinHTTPClient(conf.Jellyfin.URL, conf.Jellyfin.APIKey, conf.Jellyfin.SelfSignedCert)
	if err != nil {
		fmt.Printf("[FAIL] Jellyfin client: %v\n", err)
		failed = true
	} else if sessions, err := jf.Sessions(); err != nil {
		fmt.Printf("[FAIL] Jellyfin API (%s): %v\n", conf.Jellyfin.URL, err)
		failed = true
	} else {
		fmt.Printf("[OK]   Jellyfin API reachable (%d active sessions)\n", len(sessions))
	}

	if conf.Jellyfin.Realtime {
		if watcher, err := jellyfinrpc.NewWebSocketWatcher(conf.Jellyfin.URL, conf.Jellyfin.APIKey, conf.Jellyfin.SelfSignedCert); err != nil {
			fmt.Printf("[WARN] Jellyfin WebSocket init failed (will use HTTP polling): %v\n", err)
		} else if err := watcher.Probe(context.Background()); err != nil {
			fmt.Printf("[WARN] Jellyfin WebSocket unreachable (will fall back to HTTP polling): %v\n", err)
		} else {
			fmt.Printf("[OK]   Jellyfin WebSocket reachable (/socket real-time mode)\n")
		}
	}

	ipc := discordipc.NewClient(appIDOf(conf))
	if err := ipc.Connect(); err != nil {
		fmt.Printf("[FAIL] Discord IPC: %v\n", err)
		failed = true
	} else {
		_ = ipc.Close()
		fmt.Printf("[OK]   Discord IPC connected (App ID: %s)\n", appIDOf(conf))
	}

	if failed {
		return 1
	}
	return 0
}

func fileModTime(path string) time.Time {
	if fi, err := os.Stat(path); err == nil {
		return fi.ModTime()
	}
	return time.Time{}
}

func startWSWatcher(parent context.Context, conf Config, wsCh chan []jellyfinrpc.RawSession, connected *atomic.Bool) context.CancelFunc {
	connected.Store(false)
	if !conf.Jellyfin.Realtime {
		return func() {}
	}
	watcher, err := jellyfinrpc.NewWebSocketWatcher(conf.Jellyfin.URL, conf.Jellyfin.APIKey, conf.Jellyfin.SelfSignedCert)
	if err != nil {
		slog.Warn("Could not initialize Jellyfin WebSocket watcher; using HTTP polling", "err", err)
		return func() {}
	}
	wsCtx, cancel := context.WithCancel(parent)
	go watcher.Run(wsCtx, func(sessions []jellyfinrpc.RawSession) {
		// Always keep the latest snapshot without blocking the WebSocket reader.
		select {
		case <-wsCh:
		default:
		}
		select {
		case wsCh <- sessions:
		default:
		}
	}, connected.Store)
	return cancel
}

func handleActivityResult(ctx context.Context, client *jellyfinrpc.Client, currentlyPlaying *string, jellyfinErrLogged *bool, activity string, err error) bool {
	if err != nil {
		if errors.Is(err, jellyfinrpc.ErrContentBlacklist) {
			if *currentlyPlaying != "" {
				_ = client.ClearActivity()
				slog.Info("Cleared activity (blacklisted item)")
				*currentlyPlaying = ""
			}
			slog.Debug(err.Error())
			return true
		}
		if errors.Is(err, jellyfinrpc.ErrJellyfinRequest) {
			if jellyfinErrLogged == nil || !*jellyfinErrLogged {
				slog.Warn("Jellyfin API unreachable; retrying in background", "err", err)
				if jellyfinErrLogged != nil {
					*jellyfinErrLogged = true
				}
			} else {
				slog.Debug("Jellyfin API still unreachable", "err", err)
			}
			return true
		}
		slog.Error("Discord IPC error; reconnecting", "err", err)
		if err := retryWithBackoff(ctx, "reconnect to Discord", client.Reconnect); err != nil {
			return false
		}
		slog.Info("Reconnected to Discord!")
		return true
	}
	if jellyfinErrLogged != nil && *jellyfinErrLogged {
		slog.Info("Jellyfin API reachable again")
		*jellyfinErrLogged = false
	}
	if activity == "" && *currentlyPlaying != "" {
		_ = client.ClearActivity()
		slog.Info("Cleared activity")
		*currentlyPlaying = ""
	} else if activity != *currentlyPlaying {
		*currentlyPlaying = activity
		slog.Info(*currentlyPlaying)
	}
	return true
}

type runtimeState struct {
	conf              Config
	client            *jellyfinrpc.Client
	lastModTime       time.Time
	currentAppID      string
	currentlyPlaying  string
	jellyfinErrLogged bool
	wsCancel          context.CancelFunc
}

func reloadConfigIfChanged(ctx context.Context, confPath, urlsPath, latestUpdate string, wsCh chan []jellyfinrpc.RawSession, wsConnected *atomic.Bool, st *runtimeState) bool {
	mt := fileModTime(confPath)
	if mt.IsZero() || mt.Equal(st.lastModTime) {
		return true
	}
	st.lastModTime = mt
	newConf, err := LoadConfig(confPath)
	if err != nil {
		slog.Warn("Config changed but failed to reload; keeping previous config", "err", err)
		return true
	}
	newAppID := appIDOf(newConf)
	var reuse jellyfinrpc.PresenceSender
	if newAppID == st.currentAppID {
		reuse = st.client.Presence()
	}
	newClient, err := buildClient(newConf, urlsPath, reuse, latestUpdate)
	if err != nil {
		slog.Warn("Failed to rebuild client from updated config", "err", err)
		return true
	}
	if reuse == nil {
		_ = st.client.ClearActivity()
		_ = st.client.Close()
		if err := retryWithBackoff(ctx, "connect", newClient.Connect); err != nil {
			return false
		}
		st.currentAppID = newAppID
	}
	st.wsCancel()
	st.conf = newConf
	st.client = newClient
	st.currentlyPlaying = ""
	st.wsCancel = startWSWatcher(ctx, st.conf, wsCh, wsConnected)
	slog.Info("Config reloaded", "path", confPath)
	return true
}

func main() {
	if handled, code := maybeRunSubcommand(os.Args[1:]); handled {
		os.Exit(code)
	}

	args := parseArgs()
	if args.showVersion {
		fmt.Printf("jellyfin-rpc %s\n", jellyfinrpc.Version)
		return
	}

	confPath := args.configPath
	if confPath == "" {
		var err error
		confPath, err = getConfigPath()
		if err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "default config path couldn't be determined: %v\n", err)
			os.Exit(1)
		}
	}

	if args.checkMode {
		os.Exit(runCheck(confPath))
	}

	initLogger(args.logLevel)
	slog.Info("Initializing Jellyfin-RPC")
	latestUpdate := checkLatestVersion("")

	conf, err := LoadConfig(confPath)
	if err != nil {
		slog.Error("Config file could not be loaded", "path", confPath, "err", err)
		slog.Error("Please create a proper config file: https://github.com/khw315/jellyfin-rpc")
		os.Exit(1)
	}
	lastModTime := fileModTime(confPath)
	currentAppID := appIDOf(conf)

	urlsPath := args.imageURLs
	if urlsPath == "" {
		urlsPath, err = getURLsPath()
		if err != nil {
			slog.Error("default image urls path couldn't be determined", "err", err)
			os.Exit(1)
		}
	}

	client, err := buildClient(conf, urlsPath, nil, latestUpdate)
	if err != nil {
		slog.Error("Failed to build client", "err", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	slog.Info("Connecting to Discord")
	if err := retryWithBackoff(ctx, "connect", client.Connect); err != nil {
		return
	}
	slog.Info("Connected!")

	defer func() {
		_ = client.ClearActivity()
		_ = client.Close()
	}()

	waitDur := time.Duration(max(1, args.waitTime)) * time.Second
	ticker := time.NewTicker(waitDur)
	defer ticker.Stop()

	updateTicker := time.NewTicker(24 * time.Hour)
	defer updateTicker.Stop()

	wsCh := make(chan []jellyfinrpc.RawSession, 1)
	var wsConnected atomic.Bool
	wsCancel := startWSWatcher(ctx, conf, wsCh, &wsConnected)
	state := &runtimeState{
		conf:         conf,
		client:       client,
		lastModTime:  lastModTime,
		currentAppID: currentAppID,
		wsCancel:     wsCancel,
	}
	defer func() { state.wsCancel() }()

	handleActivity := func(activity string, err error) bool {
		return handleActivityResult(ctx, state.client, &state.currentlyPlaying, &state.jellyfinErrLogged, activity, err)
	}

	for {
		select {
		case <-ctx.Done():
			slog.Info("Shutting down Jellyfin-RPC")
			return
		case <-updateTicker.C:
			if latest := checkLatestVersion(latestUpdate); latest != "" {
				latestUpdate = latest
				state.client.SetUpdateVersion(latestUpdate)
			}
		case sessions := <-wsCh:
			activity, _, err := state.client.SetActivityFromSessions(sessions)
			if !handleActivity(activity, err) {
				return
			}
		case <-ticker.C:
			if !reloadConfigIfChanged(ctx, confPath, urlsPath, latestUpdate, wsCh, &wsConnected, state) {
				return
			}

			// When WebSocket is connected, real-time pushes handle updates; fall back to HTTP polling otherwise.
			if !wsConnected.Load() {
				activity, err := state.client.SetActivity()
				if !handleActivity(activity, err) {
					return
				}
			}
		}
	}
}
