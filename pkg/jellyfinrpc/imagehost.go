package jellyfinrpc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/khw315/jellyfin-rpc/internal/imgproc"
)

// ImageHost resolves a public image URL for a Jellyfin playback session (OCP/LSP).
type ImageHost interface {
	Resolve(s *Session) (string, error)
}

func candidateImageIDs(s *Session) []string {
	if s.NowPlayingItem.MediaType == MediaTypeMusic {
		return []string{s.NowPlayingItem.ID, s.ItemID}
	}
	return []string{s.ItemID}
}

// DirectImageHost returns the Jellyfin server's direct Primary image URL.
type DirectImageHost struct {
	Source SessionSource
}

func (h *DirectImageHost) Resolve(s *Session) (string, error) {
	return h.Source.PrimaryImageURL(candidateImageIDs(s))
}

type imgurCacheEntry struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

// ImgurHost uploads Jellyfin artwork to Imgur and caches URLs in a JSON file.
type ImgurHost struct {
	Source        SessionSource
	ClientID      string
	CachePath     string
	Processor     *imgproc.Processor // nil disables image processing
	Endpoint      string             // defaults to https://api.imgur.com/3/image
	HTTPClient    *http.Client
}

func (h *ImgurHost) Resolve(s *Session) (string, error) {
	entries, err := readJSONCache[imgurCacheEntry](h.CachePath)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if entry.ID == s.ItemID {
			if _, err := url.ParseRequestURI(entry.URL); err != nil {
				return "", err
			}
			return entry.URL, nil
		}
	}

	uploaded, err := h.upload(s)
	if err != nil {
		return "", err
	}
	entries = append(entries, imgurCacheEntry{ID: s.ItemID, URL: uploaded})
	if err := writeJSONCache(h.CachePath, entries); err != nil {
		return "", err
	}
	return uploaded, nil
}

func (h *ImgurHost) upload(s *Session) (string, error) {
	imgURL, err := h.Source.PrimaryImageURL(candidateImageIDs(s))
	if err != nil {
		return "", err
	}
	raw, err := h.Source.DownloadImage(imgURL)
	if err != nil {
		return "", err
	}
	if h.Processor != nil {
		raw, err = h.Processor.Process(raw)
		if err != nil {
			return "", err
		}
	}

	endpoint := h.Endpoint
	if endpoint == "" {
		endpoint = "https://api.imgur.com/3/image"
	}
	httpClient := h.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}

	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Client-ID "+h.ClientID)

	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var parsed struct {
		Data struct {
			Link string `json:"link"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "", err
	}
	if _, err := url.ParseRequestURI(parsed.Data.Link); err != nil {
		return "", fmt.Errorf("invalid imgur response link %q: %w", parsed.Data.Link, err)
	}
	return parsed.Data.Link, nil
}

type litterboxCacheEntry struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	Timestamp string `json:"timestamp"`
}

// LitterboxHost uploads Jellyfin artwork to litterbox.catbox.moe (72h TTL) with local cache.
type LitterboxHost struct {
	Source     SessionSource
	CachePath  string
	Processor  *imgproc.Processor // nil disables image processing
	Endpoint   string             // defaults to https://litterbox.catbox.moe/resources/internals/api.php
	HTTPClient *http.Client
	Now        func() time.Time
}

func (h *LitterboxHost) now() time.Time {
	if h.Now != nil {
		return h.Now().UTC()
	}
	return time.Now().UTC()
}

func (h *LitterboxHost) Resolve(s *Session) (string, error) {
	entries, err := readJSONCache[litterboxCacheEntry](h.CachePath)
	if err != nil {
		return "", err
	}

	now := h.now()
	active := make([]litterboxCacheEntry, 0, len(entries))
	pruned := false
	for _, entry := range entries {
		ts, parseErr := strconv.ParseInt(entry.Timestamp, 10, 64)
		if parseErr != nil || now.Sub(time.Unix(ts, 0).UTC()) >= 72*time.Hour {
			slog.Debug("Pruning expired litterbox image from cache", "id", entry.ID, "url", entry.URL)
			pruned = true
			continue
		}
		active = append(active, entry)
	}
	entries = active

	for _, entry := range entries {
		if entry.ID != s.ItemID {
			continue
		}
		slog.Debug("Found cached litterbox image url", "url", entry.URL)
		if pruned {
			_ = writeJSONCache(h.CachePath, entries)
		}
		if _, err := url.ParseRequestURI(entry.URL); err != nil {
			return "", err
		}
		return entry.URL, nil
	}

	slog.Debug("Uploading new image to litterbox")
	uploaded, err := h.upload(s, now)
	if err != nil {
		return "", err
	}
	entries = append(entries, litterboxCacheEntry{
		ID:        s.ItemID,
		URL:       uploaded,
		Timestamp: strconv.FormatInt(now.Unix(), 10),
	})
	if err := writeJSONCache(h.CachePath, entries); err != nil {
		return "", err
	}
	return uploaded, nil
}

func (h *LitterboxHost) upload(s *Session, now time.Time) (string, error) {
	imgURL, err := h.Source.PrimaryImageURL(candidateImageIDs(s))
	if err != nil {
		return "", err
	}
	raw, err := h.Source.DownloadImage(imgURL)
	if err != nil {
		return "", err
	}
	if h.Processor != nil {
		raw, err = h.Processor.Process(raw)
		if err != nil {
			return "", err
		}
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("reqtype", "fileupload")
	_ = mw.WriteField("time", "72h")
	part, err := mw.CreateFormFile("fileToUpload", now.Format(time.RFC3339)+".jpg")
	if err != nil {
		return "", err
	}
	if _, err := part.Write(raw); err != nil {
		return "", err
	}
	if err := mw.Close(); err != nil {
		return "", err
	}

	endpoint := h.Endpoint
	if endpoint == "" {
		endpoint = "https://litterbox.catbox.moe/resources/internals/api.php"
	}
	httpClient := h.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}

	req, err := http.NewRequest(http.MethodPost, endpoint, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())

	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	resBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	resURL := strings.TrimSpace(string(resBytes))
	if _, err := url.ParseRequestURI(resURL); err != nil {
		return "", fmt.Errorf("invalid litterbox response %q: %w", resURL, err)
	}
	return resURL, nil
}

// CatboxHost uploads Jellyfin artwork permanently to catbox.moe with local JSON cache.
type CatboxHost struct {
	Source     SessionSource
	UserHash   string
	CachePath  string
	Processor  *imgproc.Processor // nil disables image processing
	Endpoint   string             // defaults to https://catbox.moe/user/api.php
	HTTPClient *http.Client
}

func (h *CatboxHost) Resolve(s *Session) (string, error) {
	entries, err := readJSONCache[imgurCacheEntry](h.CachePath)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if entry.ID == s.ItemID {
			if _, err := url.ParseRequestURI(entry.URL); err != nil {
				return "", err
			}
			return entry.URL, nil
		}
	}

	uploaded, err := h.upload(s)
	if err != nil {
		return "", err
	}
	entries = append(entries, imgurCacheEntry{ID: s.ItemID, URL: uploaded})
	if err := writeJSONCache(h.CachePath, entries); err != nil {
		return "", err
	}
	return uploaded, nil
}

func (h *CatboxHost) upload(s *Session) (string, error) {
	imgURL, err := h.Source.PrimaryImageURL(candidateImageIDs(s))
	if err != nil {
		return "", err
	}
	raw, err := h.Source.DownloadImage(imgURL)
	if err != nil {
		return "", err
	}
	if h.Processor != nil {
		raw, err = h.Processor.Process(raw)
		if err != nil {
			return "", err
		}
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("reqtype", "fileupload")
	if h.UserHash != "" {
		_ = mw.WriteField("userhash", h.UserHash)
	}
	part, err := mw.CreateFormFile("fileToUpload", s.ItemID+".png")
	if err != nil {
		return "", err
	}
	if _, err := part.Write(raw); err != nil {
		return "", err
	}
	if err := mw.Close(); err != nil {
		return "", err
	}

	endpoint := h.Endpoint
	if endpoint == "" {
		endpoint = "https://catbox.moe/user/api.php"
	}
	httpClient := h.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}

	req, err := http.NewRequest(http.MethodPost, endpoint, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())

	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	resBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	resURL := strings.TrimSpace(string(resBytes))
	if _, err := url.ParseRequestURI(resURL); err != nil {
		return "", fmt.Errorf("invalid catbox response %q: %w", resURL, err)
	}
	return resURL, nil
}

func readJSONCache[T any](path string) ([]T, error) {
	if raw, err := os.ReadFile(path); err == nil {
		var entries []T
		if json.Unmarshal(raw, &entries) == nil {
			return entries, nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	empty := []T{}
	if err := writeJSONCache(path, empty); err != nil {
		return nil, err
	}
	return empty, nil
}

func writeJSONCache[T any](path string, entries []T) error {
	data, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
