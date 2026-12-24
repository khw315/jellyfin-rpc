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

func fetchProcessedImage(src SessionSource, proc *imgproc.Processor, s *Session) ([]byte, error) {
	imgURL, err := src.PrimaryImageURL(candidateImageIDs(s))
	if err != nil {
		return nil, err
	}
	raw, err := src.DownloadImage(imgURL)
	if err != nil {
		return nil, err
	}
	if proc != nil {
		return proc.Process(raw)
	}
	return raw, nil
}

func resolveCachedURL(cachePath, itemID string, uploadFn func() (string, error)) (string, error) {
	entries, err := readJSONCache[imgurCacheEntry](cachePath)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if entry.ID == itemID {
			if _, err := url.ParseRequestURI(entry.URL); err != nil {
				return "", err
			}
			return entry.URL, nil
		}
	}
	uploaded, err := uploadFn()
	if err != nil {
		return "", err
	}
	entries = append(entries, imgurCacheEntry{ID: itemID, URL: uploaded})
	if err := writeJSONCache(cachePath, entries); err != nil {
		return "", err
	}
	return uploaded, nil
}

func uploadMultipartImage(client *http.Client, endpoint, provider, filename string, fields map[string]string, raw []byte) (string, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	part, err := mw.CreateFormFile("fileToUpload", filename)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(raw); err != nil {
		return "", err
	}
	if err := mw.Close(); err != nil {
		return "", err
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("%s upload failed: HTTP %d", provider, resp.StatusCode)
	}

	resBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	resURL := strings.TrimSpace(string(resBytes))
	if _, err := url.ParseRequestURI(resURL); err != nil {
		return "", fmt.Errorf("invalid %s response %q: %w", provider, resURL, err)
	}
	return resURL, nil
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
	Source     SessionSource
	ClientID   string
	CachePath  string
	Processor  *imgproc.Processor // nil disables image processing
	Endpoint   string             // defaults to https://api.imgur.com/3/image
	HTTPClient *http.Client
}

func (h *ImgurHost) Resolve(s *Session) (string, error) {
	return resolveCachedURL(h.CachePath, s.ItemID, func() (string, error) {
		return h.upload(s)
	})
}

func (h *ImgurHost) upload(s *Session) (string, error) {
	raw, err := fetchProcessedImage(h.Source, h.Processor, s)
	if err != nil {
		return "", err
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
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("imgur upload failed: HTTP %d", resp.StatusCode)
	}

	var parsed struct {
		Data struct {
			Link string `json:"link"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&parsed); err != nil {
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
	raw, err := fetchProcessedImage(h.Source, h.Processor, s)
	if err != nil {
		return "", err
	}
	endpoint := h.Endpoint
	if endpoint == "" {
		endpoint = "https://litterbox.catbox.moe/resources/internals/api.php"
	}
	fields := map[string]string{"reqtype": "fileupload", "time": "72h"}
	return uploadMultipartImage(h.HTTPClient, endpoint, "litterbox", now.Format(time.RFC3339)+".jpg", fields, raw)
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
	return resolveCachedURL(h.CachePath, s.ItemID, func() (string, error) {
		return h.upload(s)
	})
}

func (h *CatboxHost) upload(s *Session) (string, error) {
	raw, err := fetchProcessedImage(h.Source, h.Processor, s)
	if err != nil {
		return "", err
	}
	endpoint := h.Endpoint
	if endpoint == "" {
		endpoint = "https://catbox.moe/user/api.php"
	}
	fields := map[string]string{"reqtype": "fileupload"}
	if h.UserHash != "" {
		fields["userhash"] = h.UserHash
	}
	return uploadMultipartImage(h.HTTPClient, endpoint, "catbox", s.ItemID+".png", fields, raw)
}

func readJSONCache[T any](path string) ([]T, error) {
	if raw, err := os.ReadFile(path); err == nil {
		var entries []T
		if err := json.Unmarshal(raw, &entries); err == nil {
			return entries, nil
		}
	}
	// Reset corrupt or missing cache to empty array.
	if err := writeJSONCache(path, []T{}); err != nil {
		return nil, err
	}
	return []T{}, nil
}

func writeJSONCache[T any](path string, entries []T) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
