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
	"syscall"
	"time"

	"github.com/khw315/jellyfin-rpc/pkg/jellyfinrpc"
)

type cliArgs struct {
	configPath  string
	imageURLs   string
	waitTime    int
	logLevel    string
	showVersion bool
}

func parseArgs() cliArgs {
	var a cliArgs
	flag.StringVar(&a.configPath, "c", "", "Path to the config file")
	flag.StringVar(&a.configPath, "config", "", "Path to the config file")
	flag.StringVar(&a.imageURLs, "i", "", "Path to image urls file for imgur/litterbox")
	flag.StringVar(&a.imageURLs, "image-urls-file", "", "Path to image urls file for imgur/litterbox")
	flag.IntVar(&a.waitTime, "t", 7, "Time to wait between loops in seconds")
	flag.IntVar(&a.waitTime, "wait-time", 7, "Time to wait between loops in seconds")
	flag.StringVar(&a.logLevel, "v", "info", "Sets the log level to one of: trace, debug, info, warn, error, off")
	flag.StringVar(&a.logLevel, "log-level", "info", "Sets the log level to one of: trace, debug, info, warn, error, off")
	flag.BoolVar(&a.showVersion, "V", false, "Print version")
	flag.BoolVar(&a.showVersion, "version", false, "Print version")
	flag.Parse()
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
		slog.Info(fmt.Sprintf("Attempt %d: Trying to %s", attempt, action))
		err := fn()
		if err == nil {
			return nil
		}
		slog.Error(err.Error())
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		delay = min(delay*2, maxDelay)
	}
}

func main() {
	args := parseArgs()
	if args.showVersion {
		fmt.Printf("jellyfin-rpc %s\n", jellyfinrpc.Version)
		return
	}

	initLogger(args.logLevel)
	slog.Info("Initializing Jellyfin-RPC")
	checkForUpdates()

	confPath := args.configPath
	if confPath == "" {
		var err error
		confPath, err = getConfigPath()
		if err != nil {
			slog.Error("default config path couldn't be determined", "err", err)
			os.Exit(1)
		}
	}

	conf, err := LoadConfig(confPath)
	if err != nil {
		slog.Error("Config file could not be loaded", "path", confPath, "err", err)
		slog.Error("Please create a proper config file: https://github.com/khw315/jellyfin-rpc")
		os.Exit(1)
	}

	urlsPath := args.imageURLs
	if urlsPath == "" {
		urlsPath, err = getURLsPath()
		if err != nil {
			slog.Error("default image urls path couldn't be determined", "err", err)
			os.Exit(1)
		}
	}

	builder := jellyfinrpc.NewClientBuilder().
		APIKey(conf.Jellyfin.APIKey).
		URL(conf.Jellyfin.URL).
		Usernames(conf.Jellyfin.Usernames).
		SelfSigned(conf.Jellyfin.SelfSignedCert).
		ShowPaused(conf.Discord.ShowPaused).
		ShowImages(conf.Images.EnableImages).
		UseImgur(conf.Images.ImgurImages).
		UseLitterbox(conf.Images.LitterboxImages).
		ProcessImages(conf.Images.ProcessImages).
		ImageSize(conf.Images.Size).
		ImageBackground(conf.Images.Bg).
		ImageBackgroundBlur(conf.Images.BgBlur).
		ImageCornerRadius(conf.Images.CornerRadius).
		LargeImageText("Jellyfin-RPC v" + jellyfinrpc.Version).
		ImgurURLsPath(urlsPath).
		LitterboxURLsPath(urlsPath)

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
	if conf.Discord.ApplicationID != nil {
		builder.ClientID(*conf.Discord.ApplicationID)
	}
	if conf.Discord.HasButtons {
		builder.Buttons(conf.Discord.Buttons)
	}
	if conf.Imgur.ClientID != nil {
		builder.ImgurClientID(*conf.Imgur.ClientID)
	}

	client, err := builder.Build()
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

	var currentlyPlaying string
	for {
		select {
		case <-ctx.Done():
			slog.Info("Shutting down Jellyfin-RPC")
			return
		case <-ticker.C:
			activity, err := client.SetActivity()
			if err != nil {
				if errors.Is(err, jellyfinrpc.ErrContentBlacklist) {
					slog.Debug(err.Error())
					continue
				}
				slog.Error(err.Error())
				if err := retryWithBackoff(ctx, "reconnect", client.Reconnect); err != nil {
					return
				}
				slog.Info("Reconnected!")
				continue
			}

			if activity == "" && currentlyPlaying != "" {
				_ = client.ClearActivity()
				slog.Info("Cleared activity")
				currentlyPlaying = ""
			} else if activity != currentlyPlaying {
				currentlyPlaying = activity
				slog.Info(currentlyPlaying)
			}
		}
	}
}
