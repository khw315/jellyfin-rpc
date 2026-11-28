package jellyfinrpc

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/khw315/jellyfin-rpc/internal/discordipc"
)

// FormattedActivity is the output of a MediaFormatter for a given Session.
type FormattedActivity struct {
	Details           string
	State             string
	ImageText         string
	ActivityType      *discordipc.ActivityType
	StatusDisplayType StatusType
}

// MediaFormatter formats a Jellyfin Session into Discord activity strings (OCP/LSP).
type MediaFormatter interface {
	Format(s *Session) FormattedActivity
}

func ptrActivityType(t discordipc.ActivityType) *discordipc.ActivityType { return &t }

func strOrEmpty(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// sanitizeDisplayFormat collapses whitespace, deduplicates {sep}, and strips leading/trailing {sep}.
func sanitizeDisplayFormat(input string) string {
	result := strings.Join(strings.Fields(input), " ")
	for strings.Contains(result, "{sep}{sep}") || strings.Contains(result, "{sep} {sep}") {
		result = strings.ReplaceAll(result, "{sep}{sep}", "{sep}")
		result = strings.ReplaceAll(result, "{sep} {sep}", "{sep}")
	}
	for strings.HasPrefix(result, "{sep}") {
		result = strings.TrimLeft(result[len("{sep}"):], " \t\n\r")
	}
	for strings.HasSuffix(result, "{sep}") {
		result = strings.TrimRight(result[:len(result)-len("{sep}")], " \t\n\r")
	}
	return result
}

// clampDiscordText enforces Discord's 3..128 character bounds using LRM padding when < 3.
func clampDiscordText(s string) string {
	if utf8.RuneCountInString(s) > 128 {
		return string([]rune(s)[:128])
	}
	if len(s) < 3 {
		return s + "\u200e\u200e\u200e"
	}
	return s
}

// MusicFormatter formats MediaTypeMusic sessions.
type MusicFormatter struct{ Opts DisplayOptions }

func (f MusicFormatter) parse(s *Session, tpl string) string {
	year := ""
	if s.NowPlayingItem.ProductionYear != nil {
		year = strconv.FormatInt(*s.NowPlayingItem.ProductionYear, 10)
	}
	r := strings.NewReplacer(
		"{track}", s.NowPlayingItem.Name,
		"{album}", s.NowPlayingItem.Album,
		"{artists}", s.FormatArtists(),
		"{genres}", strings.Join(s.NowPlayingItem.Genres, ", "),
		"{year}", year,
		"{version}", Version,
	)
	sanitized := sanitizeDisplayFormat(r.Replace(strings.TrimSpace(tpl)))
	return strings.ReplaceAll(sanitized, "{sep}", f.Opts.Separator)
}

func (f MusicFormatter) Format(s *Session) FormattedActivity {
	detailsTpl := strings.ReplaceAll(strOrEmpty(f.Opts.Display.DetailsText), "{__default}", "{track}")
	stateTpl := strings.ReplaceAll(strOrEmpty(f.Opts.Display.StateText), "{__default}", "By {artists} {sep} ")
	return FormattedActivity{
		Details:           f.parse(s, detailsTpl),
		State:             f.parse(s, stateTpl),
		ImageText:         f.parse(s, strOrEmpty(f.Opts.Display.ImageText)),
		ActivityType:      ptrActivityType(discordipc.ActivityTypeListening),
		StatusDisplayType: f.Opts.StatusDisplayType,
	}
}

// MovieFormatter formats MediaTypeMovie sessions.
type MovieFormatter struct{ Opts DisplayOptions }

func (f MovieFormatter) parse(s *Session, tpl string) string {
	year := ""
	if s.NowPlayingItem.ProductionYear != nil {
		year = strconv.FormatInt(*s.NowPlayingItem.ProductionYear, 10)
	}
	critic := ""
	if s.NowPlayingItem.CriticRating != nil {
		critic = fmt.Sprintf("🍅 %d/100", *s.NowPlayingItem.CriticRating)
	}
	community := ""
	if s.NowPlayingItem.CommunityRating != nil {
		community = fmt.Sprintf("⭐ %.1f/10", *s.NowPlayingItem.CommunityRating)
	}
	r := strings.NewReplacer(
		"{title}", s.NowPlayingItem.Name,
		"{original-title}", s.NowPlayingItem.OriginalTitle,
		"{genres}", strings.Join(s.NowPlayingItem.Genres, ", "),
		"{year}", year,
		"{critic-score}", critic,
		"{community-score}", community,
		"{version}", Version,
	)
	sanitized := sanitizeDisplayFormat(r.Replace(strings.TrimSpace(tpl)))
	return strings.ReplaceAll(sanitized, "{sep}", f.Opts.Separator)
}

func (f MovieFormatter) Format(s *Session) FormattedActivity {
	detailsTpl := strings.ReplaceAll(strOrEmpty(f.Opts.Display.DetailsText), "{__default}", "{title}")
	stateTpl := strings.ReplaceAll(strOrEmpty(f.Opts.Display.StateText), "{__default}", "")
	return FormattedActivity{
		Details:           f.parse(s, detailsTpl),
		State:             f.parse(s, stateTpl),
		ImageText:         f.parse(s, strOrEmpty(f.Opts.Display.ImageText)),
		ActivityType:      ptrActivityType(discordipc.ActivityTypeWatching),
		StatusDisplayType: f.Opts.StatusDisplayType,
	}
}

// EpisodeFormatter formats MediaTypeEpisode sessions.
type EpisodeFormatter struct{ Opts DisplayOptions }

func (f EpisodeFormatter) parse(s *Session, tpl string) string {
	season := int32(0)
	if s.NowPlayingItem.ParentIndexNumber != nil {
		season = *s.NowPlayingItem.ParentIndexNumber
	}
	epStart := int32(0)
	if s.NowPlayingItem.IndexNumber != nil {
		epStart = *s.NowPlayingItem.IndexNumber
	}
	episode := strconv.FormatInt(int64(epStart), 10)
	episodePadded := fmt.Sprintf("%02d", epStart)
	if s.NowPlayingItem.IndexNumberEnd != nil {
		epEnd := *s.NowPlayingItem.IndexNumberEnd
		episode = fmt.Sprintf("%d-%d", epStart, epEnd)
		episodePadded = fmt.Sprintf("%02d-%02d", epStart, epEnd)
	}
	year := ""
	if s.NowPlayingItem.ProductionYear != nil {
		year = strconv.FormatInt(*s.NowPlayingItem.ProductionYear, 10)
	}
	r := strings.NewReplacer(
		"{show-title}", s.NowPlayingItem.SeriesName,
		"{title}", s.NowPlayingItem.Name,
		"{original-title}", s.NowPlayingItem.OriginalTitle,
		"{episode}", episode,
		"{episode-padded}", episodePadded,
		"{season}", strconv.FormatInt(int64(season), 10),
		"{season-padded}", fmt.Sprintf("%02d", season),
		"{year}", year,
		"{genres}", strings.Join(s.NowPlayingItem.Genres, ", "),
		"{studio}", s.NowPlayingItem.SeriesStudio,
		"{version}", Version,
	)
	sanitized := sanitizeDisplayFormat(r.Replace(strings.TrimSpace(tpl)))
	return strings.ReplaceAll(sanitized, "{sep}", f.Opts.Separator)
}

func (f EpisodeFormatter) Format(s *Session) FormattedActivity {
	detailsTpl := strings.ReplaceAll(strOrEmpty(f.Opts.Display.DetailsText), "{__default}", "{show-title}")
	stateTpl := strings.ReplaceAll(strOrEmpty(f.Opts.Display.StateText), "{__default}", "")
	return FormattedActivity{
		Details:           f.parse(s, detailsTpl),
		State:             f.parse(s, stateTpl),
		ImageText:         f.parse(s, strOrEmpty(f.Opts.Display.ImageText)),
		ActivityType:      ptrActivityType(discordipc.ActivityTypeWatching),
		StatusDisplayType: f.Opts.StatusDisplayType,
	}
}

// BookFormatter formats MediaTypeBook sessions.
type BookFormatter struct{ StatusDisplayType StatusType }

func (f BookFormatter) Format(s *Session) FormattedActivity {
	state := ""
	if s.PlayState.PositionTicks != nil {
		state = fmt.Sprintf("Reading page %d", *s.PlayState.PositionTicks/10000)
	}
	return FormattedActivity{
		Details:           s.NowPlayingItem.Name,
		State:             state,
		ActivityType:      nil, // matches Rust MediaType::Book => ()
		StatusDisplayType: f.StatusDisplayType,
	}
}

// AudioBookFormatter formats MediaTypeAudioBook sessions.
type AudioBookFormatter struct{ StatusDisplayType StatusType }

func (f AudioBookFormatter) Format(s *Session) FormattedActivity {
	details := s.NowPlayingItem.Name
	if s.NowPlayingItem.Album != "" {
		details = s.NowPlayingItem.Album
	}
	artists := s.FormatArtists()
	genres := strings.Join(s.NowPlayingItem.Genres, ", ")
	state := ""
	if artists != "" {
		state = "By " + artists
	}
	if state != "" && genres != "" {
		state += " - "
	}
	state += genres
	return FormattedActivity{
		Details:           details,
		State:             state,
		ActivityType:      ptrActivityType(discordipc.ActivityTypeListening),
		StatusDisplayType: f.StatusDisplayType,
	}
}

// LiveTVFormatter formats MediaTypeLiveTv sessions.
type LiveTVFormatter struct{ StatusDisplayType StatusType }

func (f LiveTVFormatter) Format(s *Session) FormattedActivity {
	return FormattedActivity{
		Details:           s.NowPlayingItem.Name,
		State:             "Live TV",
		ActivityType:      ptrActivityType(discordipc.ActivityTypeWatching),
		StatusDisplayType: f.StatusDisplayType,
	}
}

// DefaultFormatter is the fallback formatter for any other media type.
type DefaultFormatter struct{ StatusDisplayType StatusType }

func (f DefaultFormatter) Format(s *Session) FormattedActivity {
	return FormattedActivity{
		Details:           s.NowPlayingItem.Name,
		State:             strings.Join(s.NowPlayingItem.Genres, ", "),
		ActivityType:      ptrActivityType(discordipc.ActivityTypeWatching),
		StatusDisplayType: f.StatusDisplayType,
	}
}
