// Package update checks and installs releases published by apix.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const Current = "1.0.10"
const Feed = "https://apix.aaxxs.com/update.json"
const downloadPrefix = "/apix/"

var ErrNoRelease = errors.New("no published release")

type Release struct {
	Version      string   `json:"version"`
	URL          string   `json:"downloadUrl"`
	ReleaseNotes []string `json:"releaseNotes"`
}

type releaseAsset struct {
	Name, URL, Digest string
	Size              int64
}

func Latest(ctx context.Context, client *http.Client, feed string) (Release, error) {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feed, nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "apix/"+Current)
	resp, err := client.Do(req)
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return Release{}, ErrNoRelease
	}
	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("update feed: %s", resp.Status)
	}
	const maxMetadataBytes = 1 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxMetadataBytes+1))
	if err != nil {
		return Release{}, err
	}
	if len(data) > maxMetadataBytes {
		return Release{}, errors.New("update feed: response is too large")
	}
	var release Release
	if err := json.Unmarshal(data, &release); err != nil {
		return Release{}, fmt.Errorf("update feed: %w", err)
	}
	if _, valid := parse(release.Version); !valid {
		return Release{}, errors.New("update feed: invalid version")
	}
	release.URL = release.downloadDirectory()
	if release.URL == "" {
		return Release{}, errors.New("update feed: download URL must point to the HTTPS directory for this version")
	}
	return release, nil
}

func (release Release) downloadDirectory() string {
	if _, valid := parse(release.Version); !valid {
		return ""
	}
	address, err := url.Parse(release.URL)
	if err != nil || !validDownloadURL(address) || strings.TrimSuffix(address.EscapedPath(), "/") != downloadPrefix+release.Version {
		return ""
	}
	return strings.TrimSuffix(release.URL, "/")
}

func validDownloadURL(address *url.URL) bool {
	return address.Scheme == "https" && address.Hostname() != "" && address.Opaque == "" && address.User == nil &&
		address.RawQuery == "" && !address.ForceQuery && address.Fragment == ""
}

func Newer(current, latest string) bool {
	a, okA := parse(strings.TrimPrefix(current, "v"))
	b, okB := parse(strings.TrimPrefix(latest, "v"))
	if !okA || !okB {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return b[i] > a[i]
		}
	}
	return false
}

func parse(version string) ([3]int, bool) {
	var parts [3]int
	fields := strings.Split(version, ".")
	if len(fields) != 3 {
		return parts, false
	}
	for i, field := range fields {
		if field == "" || (len(field) > 1 && field[0] == '0') {
			return parts, false
		}
		if strings.Trim(field, "0123456789") != "" {
			return parts, false
		}
		n, err := strconv.Atoi(field)
		if err != nil || n < 0 || n > 1<<20 {
			return parts, false
		}
		parts[i] = n
	}
	return parts, true
}
