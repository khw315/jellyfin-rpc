package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/khw315/jellyfin-rpc/pkg/jellyfinrpc"
)

func TestParseExampleJSON(t *testing.T) {
	examplePath := filepath.Join("..", "..", "example.json")
	cfg, err := LoadConfig(examplePath)
	if err != nil {
		t.Fatalf("LoadConfig(example.json): %v", err)
	}
	if cfg.Jellyfin.URL != "https://example.com/" {
		t.Fatalf("unexpected url: %q", cfg.Jellyfin.URL)
	}
	if len(cfg.Jellyfin.Usernames) != 1 || cfg.Jellyfin.Usernames[0] != "your_username_here" {
		t.Fatalf("unexpected usernames: %+v", cfg.Jellyfin.Usernames)
	}
	if !cfg.Images.EnableImages || !cfg.Images.ImgurImages || cfg.Images.LitterboxImages {
		t.Fatalf("unexpected images config: %+v", cfg.Images)
	}
	if cfg.Images.Size == nil || *cfg.Images.Size != 512 {
		t.Fatalf("expected image size 512, got %v", cfg.Images.Size)
	}
	if len(cfg.Jellyfin.Blacklist.MediaTypes) != 4 {
		t.Fatalf("expected 4 blacklisted media types, got %d", len(cfg.Jellyfin.Blacklist.MediaTypes))
	}
	for name, got := range map[string]*jellyfinrpc.StatusType{
		"music":    cfg.Jellyfin.Music.StatusDisplayType,
		"movies":   cfg.Jellyfin.Movies.StatusDisplayType,
		"episodes": cfg.Jellyfin.Episodes.StatusDisplayType,
	} {
		if got == nil || *got != jellyfinrpc.StatusTypeDetails {
			t.Fatalf("expected %s status_display_type=details, got %v", name, got)
		}
	}
}

func TestPolymorphicConfigFields(t *testing.T) {
	raw := `{
		"jellyfin": {
			"url": "http://localhost:8096",
			"api_key": "secret",
			"username": ["alice", "bob"],
			"music": {
				"display": "genres, year",
				"status_display_type": "details"
			},
			"episodes": {
				"display": {
					"details_text": "{show-title}",
					"state_text": "S{season-padded}E{episode-padded}",
					"image_text": "{studio}"
				},
				"status_display_type": "state"
			}
		}
	}`
	cfg, err := ParseConfig([]byte(raw))
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	if len(cfg.Jellyfin.Usernames) != 2 || cfg.Jellyfin.Usernames[1] != "bob" {
		t.Fatalf("unexpected usernames: %+v", cfg.Jellyfin.Usernames)
	}
	if cfg.Jellyfin.Music.StatusDisplayType == nil || *cfg.Jellyfin.Music.StatusDisplayType != jellyfinrpc.StatusTypeDetails {
		t.Fatalf("expected StatusTypeDetails, got %v", cfg.Jellyfin.Music.StatusDisplayType)
	}
	if cfg.Jellyfin.Episodes.Display == nil || *cfg.Jellyfin.Episodes.Display.StateText != "S{season-padded}E{episode-padded}" {
		t.Fatalf("unexpected episode display: %+v", cfg.Jellyfin.Episodes.Display)
	}
	if !cfg.Discord.ShowPaused || !cfg.Images.ProcessImages || !cfg.Images.Bg {
		t.Fatalf("expected default true flags, got paused=%v process=%v bg=%v", cfg.Discord.ShowPaused, cfg.Images.ProcessImages, cfg.Images.Bg)
	}

	// Ensure missing file returns error
	if _, err := LoadConfig(filepath.Join(os.TempDir(), "nonexistent-jf-rpc.json")); err == nil {
		t.Fatal("expected error for missing config file")
	}
}
