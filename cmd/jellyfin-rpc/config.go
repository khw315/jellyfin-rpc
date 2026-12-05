package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/khw315/jellyfin-rpc/pkg/jellyfinrpc"
)

// Config is the resolved runtime configuration loaded from main.json.
type Config struct {
	Jellyfin JellyfinConfig
	Discord  DiscordConfig
	Imgur    ImgurConfig
	Catbox   CatboxConfig
	Images   ImagesConfig
}

type JellyfinConfig struct {
	URL              string
	APIKey           string
	Usernames        []string
	Music            DisplayConfig
	Movies           DisplayConfig
	Episodes         DisplayConfig
	Blacklist        BlacklistConfig
	WhitelistDevices []string
	Realtime         bool
	SelfSignedCert   bool
	ShowSimple       bool
	AppendPrefix     bool
	AddDivider       bool
}

type DisplayConfig struct {
	Display           *jellyfinrpc.DisplayFormat
	Separator         *string
	StatusDisplayType *jellyfinrpc.StatusType
}

type BlacklistConfig struct {
	MediaTypes []jellyfinrpc.MediaType
	Libraries  []string
	Devices    []string
}

type DiscordConfig struct {
	ApplicationID     *string
	Buttons           []jellyfinrpc.Button
	HasButtons        bool
	ShowPaused        bool
	PauseTimeout      int
	StatusDisplayType *jellyfinrpc.StatusType
}

type ImgurConfig struct {
	ClientID *string
}

type CatboxConfig struct {
	UserHash *string
}

type ImagesConfig struct {
	EnableImages    bool
	ImgurImages     bool
	CatboxImages    bool
	LitterboxImages bool
	ProcessImages   bool
	Size            *uint32
	Bg              bool
	BgBlur          float32
	CornerRadius    *float32
}

// Raw JSON types supporting polymorphic username & display fields.

type rawConfig struct {
	Jellyfin rawJellyfin `json:"jellyfin"`
	Discord  *rawDiscord `json:"discord"`
	Imgur    *rawImgur   `json:"imgur"`
	Catbox   *rawCatbox  `json:"catbox"`
	Images   *rawImages  `json:"images"`
}

type rawJellyfin struct {
	URL              string             `json:"url"`
	APIKey           string             `json:"api_key"`
	Username         flexibleUsernames  `json:"username"`
	Music            *rawDisplayOptions `json:"music"`
	Movies           *rawDisplayOptions `json:"movies"`
	Episodes         *rawDisplayOptions `json:"episodes"`
	Blacklist        *rawBlacklist      `json:"blacklist"`
	WhitelistDevices []string           `json:"whitelist_devices"`
	Realtime         *bool              `json:"realtime"`
	SelfSignedCert   *bool              `json:"self_signed_cert"`
	ShowSimple       *bool              `json:"show_simple"`
	AppendPrefix     *bool              `json:"append_prefix"`
	AddDivider       *bool              `json:"add_divider"`
}

type flexibleUsernames []string

func (u *flexibleUsernames) UnmarshalJSON(data []byte) error {
	var list []string
	if err := json.Unmarshal(data, &list); err == nil {
		*u = list
		return nil
	}
	var single string
	if err := json.Unmarshal(data, &single); err == nil {
		parts := strings.Split(single, ",")
		cleaned := make([]string, 0, len(parts))
		for _, p := range parts {
			if trimmed := strings.TrimSpace(p); trimmed != "" {
				cleaned = append(cleaned, trimmed)
			}
		}
		*u = cleaned
		return nil
	}
	return errors.New("jellyfin.username must be a string or array of strings")
}

type rawDisplayOptions struct {
	Display           *flexibleDisplay `json:"display"`
	Separator         *string          `json:"separator"`
	StatusDisplayType *string          `json:"status_display_type"`
}

type flexibleDisplay struct {
	format jellyfinrpc.DisplayFormat
}

func (d *flexibleDisplay) UnmarshalJSON(data []byte) error {
	var list []string
	if err := json.Unmarshal(data, &list); err == nil {
		d.format = jellyfinrpc.DisplayFormatFromSlice(list)
		return nil
	}
	var csv string
	if err := json.Unmarshal(data, &csv); err == nil {
		d.format = jellyfinrpc.DisplayFormatFromCSV(csv)
		return nil
	}
	var custom jellyfinrpc.DisplayFormat
	if err := json.Unmarshal(data, &custom); err == nil {
		d.format = custom
		return nil
	}
	return errors.New("display must be a string, array of strings, or DisplayFormat object")
}

type rawBlacklist struct {
	MediaTypes []jellyfinrpc.MediaType `json:"media_types"`
	Libraries  []string                `json:"libraries"`
	Devices    []string                `json:"devices"`
}

type rawDiscord struct {
	ApplicationID     *string               `json:"application_id"`
	Buttons           *[]jellyfinrpc.Button `json:"buttons"`
	ShowPaused        *bool                 `json:"show_paused"`
	PauseTimeout      *int                  `json:"pause_timeout"`
	StatusDisplayType *string               `json:"status_display_type"`
}

type rawImgur struct {
	ClientID *string `json:"client_id"`
}

type rawCatbox struct {
	UserHash *string `json:"userhash"`
}

type rawImages struct {
	EnableImages    *bool    `json:"enable_images"`
	ImgurImages     *bool    `json:"imgur_images"`
	CatboxImages    *bool    `json:"catbox_images"`
	LitterboxImages *bool    `json:"litterbox_images"`
	ProcessImages   *bool    `json:"process_images"`
	Size            *uint32  `json:"size"`
	Bg              *bool    `json:"bg"`
	BgBlur          *float32 `json:"bg_blur"`
	CornerRadius    *float32 `json:"corner_radius"`
}

func parseDisplayConfig(raw *rawDisplayOptions) DisplayConfig {
	if raw == nil {
		return DisplayConfig{}
	}
	cfg := DisplayConfig{Separator: raw.Separator}
	if raw.Display != nil {
		f := raw.Display.format
		cfg.Display = &f
	}
	if raw.StatusDisplayType != nil {
		if st, err := jellyfinrpc.ParseStatusType(*raw.StatusDisplayType); err == nil {
			cfg.StatusDisplayType = &st
		}
	}
	return cfg
}

func boolOr(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}

// LoadConfig reads and parses a Jellyfin-RPC JSON configuration file.
func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	return ParseConfig(data)
}

// ParseConfig unmarshals raw JSON bytes into a Config with defaults applied.
func ParseConfig(data []byte) (Config, error) {
	var raw rawConfig
	if err := json.Unmarshal(data, &raw); err != nil {
		return Config{}, err
	}

	jfURL := raw.Jellyfin.URL
	if jfURL != "" && !strings.HasSuffix(jfURL, "/") {
		jfURL += "/"
	}

	cfg := Config{
		Jellyfin: JellyfinConfig{
			URL:              jfURL,
			APIKey:           raw.Jellyfin.APIKey,
			Usernames:        raw.Jellyfin.Username,
			Music:            parseDisplayConfig(raw.Jellyfin.Music),
			Movies:           parseDisplayConfig(raw.Jellyfin.Movies),
			Episodes:         parseDisplayConfig(raw.Jellyfin.Episodes),
			WhitelistDevices: raw.Jellyfin.WhitelistDevices,
			Realtime:         boolOr(raw.Jellyfin.Realtime, true),
			SelfSignedCert:   boolOr(raw.Jellyfin.SelfSignedCert, false),
			ShowSimple:       boolOr(raw.Jellyfin.ShowSimple, false),
			AppendPrefix:     boolOr(raw.Jellyfin.AppendPrefix, false),
			AddDivider:       boolOr(raw.Jellyfin.AddDivider, false),
		},
		Discord: DiscordConfig{ShowPaused: true},
		Images: ImagesConfig{
			ProcessImages: true,
			Bg:            true,
			BgBlur:        3.0,
		},
	}
	defaultRadius := float32(4.0)
	cfg.Images.CornerRadius = &defaultRadius

	if raw.Jellyfin.Blacklist != nil {
		cfg.Jellyfin.Blacklist = BlacklistConfig{
			MediaTypes: raw.Jellyfin.Blacklist.MediaTypes,
			Libraries:  raw.Jellyfin.Blacklist.Libraries,
			Devices:    raw.Jellyfin.Blacklist.Devices,
		}
	}
	if raw.Discord != nil {
		cfg.Discord.ApplicationID = raw.Discord.ApplicationID
		cfg.Discord.ShowPaused = boolOr(raw.Discord.ShowPaused, true)
		if raw.Discord.PauseTimeout != nil && *raw.Discord.PauseTimeout > 0 {
			cfg.Discord.PauseTimeout = *raw.Discord.PauseTimeout
		}
		if raw.Discord.StatusDisplayType != nil {
			if st, err := jellyfinrpc.ParseStatusType(*raw.Discord.StatusDisplayType); err == nil {
				cfg.Discord.StatusDisplayType = &st
			}
		}
		if raw.Discord.Buttons != nil {
			cfg.Discord.Buttons = *raw.Discord.Buttons
			cfg.Discord.HasButtons = true
		}
	}
	if raw.Imgur != nil {
		cfg.Imgur.ClientID = raw.Imgur.ClientID
	}
	if raw.Catbox != nil {
		cfg.Catbox.UserHash = raw.Catbox.UserHash
	}
	if raw.Images != nil {
		cfg.Images.EnableImages = boolOr(raw.Images.EnableImages, false)
		cfg.Images.ImgurImages = boolOr(raw.Images.ImgurImages, false)
		cfg.Images.CatboxImages = boolOr(raw.Images.CatboxImages, false)
		cfg.Images.LitterboxImages = boolOr(raw.Images.LitterboxImages, false)
		cfg.Images.ProcessImages = boolOr(raw.Images.ProcessImages, true)
		cfg.Images.Size = raw.Images.Size
		cfg.Images.Bg = boolOr(raw.Images.Bg, true)
		if raw.Images.BgBlur != nil {
			cfg.Images.BgBlur = *raw.Images.BgBlur
		}
		if raw.Images.CornerRadius != nil {
			cfg.Images.CornerRadius = raw.Images.CornerRadius
		}
	}

	return cfg, nil
}

func defaultAppDir() (string, error) {
	if runtime.GOOS == "windows" {
		appData := os.Getenv("APPDATA")
		if appData == "" {
			return "", errors.New("APPDATA environment variable is not set")
		}
		return filepath.Join(appData, "jellyfin-rpc"), nil
	}
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "jellyfin-rpc"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot determine home directory: %w", err)
	}
	return filepath.Join(home, ".config", "jellyfin-rpc"), nil
}

func getConfigPath() (string, error) {
	dir, err := defaultAppDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "main.json"), nil
}

func getURLsPath() (string, error) {
	dir, err := defaultAppDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "urls.json"), nil
}
