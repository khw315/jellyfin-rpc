package jellyfinrpc

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// SessionSource abstracts Jellyfin API calls (DIP boundary).
type SessionSource interface {
	Sessions() ([]RawSession, error)
	VirtualFolders() ([]VirtualFolder, error)
	PrimaryImageURL(ids []string) (string, error)
	DownloadImage(imageURL string) ([]byte, error)
}

// JellyfinHTTPClient implements SessionSource over HTTP/HTTPS.
type JellyfinHTTPClient struct {
	baseURL *url.URL
	apiKey  string
	http    *http.Client
}

// NewJellyfinHTTPClient creates an authenticated Jellyfin API client.
func NewJellyfinHTTPClient(rawURL, apiKey string, selfSigned bool) (*JellyfinHTTPClient, error) {
	if !strings.HasSuffix(rawURL, "/") {
		rawURL += "/"
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("invalid jellyfin url %q", rawURL)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if selfSigned {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // explicitly requested by user config
	}
	return &JellyfinHTTPClient{
		baseURL: parsed,
		apiKey:  apiKey,
		http: &http.Client{
			Transport: transport,
			Timeout:   15 * time.Second,
		},
	}, nil
}

func (j *JellyfinHTTPClient) doGet(endpoint string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", fmt.Sprintf(`MediaBrowser Token="%s"`, j.apiKey))
	req.Header.Set("X-Emby-Token", j.apiKey)
	return j.http.Do(req)
}

func (j *JellyfinHTTPClient) resolve(rel string) string {
	return j.baseURL.ResolveReference(&url.URL{Path: rel}).String()
}

// Sessions fetches active sessions from GET /Sessions.
func (j *JellyfinHTTPClient) Sessions() ([]RawSession, error) {
	resp, err := j.doGet(j.resolve("Sessions"))
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("jellyfin /Sessions returned HTTP %d", resp.StatusCode)
	}
	var sessions []RawSession
	if err := json.NewDecoder(resp.Body).Decode(&sessions); err != nil {
		return nil, err
	}
	return sessions, nil
}

// VirtualFolders fetches library definitions from GET /Library/VirtualFolders.
func (j *JellyfinHTTPClient) VirtualFolders() ([]VirtualFolder, error) {
	resp, err := j.doGet(j.resolve("Library/VirtualFolders"))
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("jellyfin /Library/VirtualFolders returned HTTP %d", resp.StatusCode)
	}
	var folders []VirtualFolder
	if err := json.NewDecoder(resp.Body).Decode(&folders); err != nil {
		return nil, err
	}
	return folders, nil
}

// PrimaryImageURL checks candidate item IDs and returns the first valid Primary image URL.
func (j *JellyfinHTTPClient) PrimaryImageURL(ids []string) (string, error) {
	for _, id := range ids {
		if id == "" {
			continue
		}
		imgURL := j.resolve("Items/" + id + "/Images/Primary")
		resp, err := j.doGet(imgURL)
		if err != nil {
			return "", err
		}
		// Read at most 4 KiB to inspect error text without buffering multi-MB images into memory.
		snippet, readErr := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		if readErr != nil {
			return "", readErr
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			continue
		}
		if !strings.Contains(string(snippet), "does not have an image of type Primary") {
			return imgURL, nil
		}
	}
	return "", ErrNoImage
}

// DownloadImage downloads raw image bytes from Jellyfin (capped at 32 MiB).
func (j *JellyfinHTTPClient) DownloadImage(imageURL string) ([]byte, error) {
	resp, err := j.doGet(imageURL)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("jellyfin image download returned HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 32<<20))
}
