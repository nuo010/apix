package update

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type updateTransport func(*http.Request) (*http.Response, error)

func (transport updateTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func TestOfferSelectsPlatformZIPWithChecksum(t *testing.T) {
	const directory = "https://downloads.example.test/apix/9.1.2"
	release := Release{Version: "9.1.2", URL: directory}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("package")))
	for _, platform := range []struct{ goos, arch, kind string }{
		{"windows", "amd64", portable}, {"windows", "arm64", portable},
		{"darwin", "amd64", bundle}, {"darwin", "arm64", bundle},
	} {
		t.Run(platform.goos+"/"+platform.arch, func(t *testing.T) {
			name := "apix-9.1.2-" + platform.goos + "-" + platform.arch + ".zip"
			address := directory + "/" + name
			for _, checksum := range []string{digest + "  " + name, "invalid", ""} {
				client := &http.Client{Transport: updateTransport(func(req *http.Request) (*http.Response, error) {
					if req.Header.Get("User-Agent") != "apix/"+Current {
						t.Error("missing updater user agent")
					}
					resp := &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}
					switch {
					case req.Method == http.MethodGet && req.URL.String() == address+".sha256" && checksum != "":
						resp.StatusCode, resp.Body = http.StatusOK, io.NopCloser(strings.NewReader(checksum))
					case req.Method == http.MethodHead && req.URL.String() == address:
						resp.StatusCode, resp.ContentLength = http.StatusOK, 7
					}
					return resp, nil
				})}
				offer, err := release.offerFor(t.Context(), client, platform.goos, platform.arch, "apix", platform.kind)
				want := strings.HasPrefix(checksum, digest)
				if offer.Available() != want || (err == nil) != want {
					t.Fatalf("checksum %q: offer %+v, error %v", checksum, offer, err)
				}
				if want && offer.asset != (releaseAsset{Name: name, URL: address, Size: 7, Digest: "sha256:" + digest}) {
					t.Fatalf("unexpected package: %+v", offer.asset)
				}
			}
		})
	}
}

func TestOfferReportsFailureAndRetriesPackageDiscovery(t *testing.T) {
	release := Release{Version: "9.1.2", URL: "https://downloads.example.test/apix/9.1.2"}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("package")))
	for _, phase := range []string{"checksum", "package"} {
		t.Run(phase, func(t *testing.T) {
			fail := true
			client := &http.Client{Transport: updateTransport(func(req *http.Request) (*http.Response, error) {
				resp := &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, ContentLength: 7}
				if req.Method == http.MethodGet {
					resp.Body = io.NopCloser(strings.NewReader(digest))
				}
				if fail && ((phase == "checksum" && req.Method == http.MethodGet) || (phase == "package" && req.Method == http.MethodHead)) {
					resp.StatusCode = http.StatusServiceUnavailable
				}
				return resp, nil
			})}
			offer, err := release.offerFor(t.Context(), client, "windows", "amd64", "apix.exe", portable)
			if offer.Available() || err == nil || !strings.Contains(err.Error(), "update "+phase+": HTTP 503") {
				t.Fatalf("missing actionable failure: offer %+v, error %v", offer, err)
			}
			fail = false
			if offer, err := release.offerFor(t.Context(), client, "windows", "amd64", "apix.exe", portable); !offer.Available() || err != nil {
				t.Fatalf("retry did not recover: offer %+v, error %v", offer, err)
			}
		})
	}
}

func TestDownloadVerifiesSizeAndChecksumAndRemovesFailures(t *testing.T) {
	for _, body := range []string{"package", "damaged", "short", "package with excess"} {
		t.Run(body, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.(http.Flusher).Flush()
				_, _ = io.WriteString(w, body)
			}))
			defer server.Close()
			path := filepath.Join(t.TempDir(), "update.zip")
			asset := releaseAsset{URL: server.URL, Size: int64(len("package")), Digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("package")))}
			err := download(t.Context(), server.Client(), asset, path, nil)
			if body == "package" {
				data, readErr := os.ReadFile(path)
				if err != nil || readErr != nil || string(data) != body {
					t.Fatalf("verified package = %q, errors: %v / %v", data, err, readErr)
				}
			} else if _, statErr := os.Stat(path); err == nil || !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("bad download was kept or accepted: download %v, stat %v", err, statErr)
			}
		})
	}
}

func TestDownloadRedirectsStayOnConfiguredHTTPSHost(t *testing.T) {
	initial, err := http.NewRequest(http.MethodGet, "https://downloads.example.test/apix/9.1.2/package", nil)
	if err != nil {
		t.Fatal(err)
	}
	for target, want := range map[string]bool{
		"https://downloads.example.test/apix/9.1.2/mirror": true,
		"https://downloads.example.test/another/path":      false,
		"http://downloads.example.test/apix/package":       false,
		"https://other.example.test/apix/package":          false,
		"https://downloads.example.test:444/apix/package":  false,
	} {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := assetRedirect(req, []*http.Request{initial}) == nil; got != want {
			t.Errorf("redirect %q accepted = %t, want %t", target, got, want)
		}
	}
}

func TestUnpackAppAndRejectArchiveTraversal(t *testing.T) {
	for _, unsafe := range []bool{false, true} {
		t.Run(fmt.Sprint(unsafe), func(t *testing.T) {
			dir := t.TempDir()
			archive := filepath.Join(dir, "release.zip")
			file, err := os.Create(archive)
			if err != nil {
				t.Fatal(err)
			}
			writer := zip.NewWriter(file)
			names := []string{"apix.app/Contents/MacOS/apix", "apix.app/Contents/Info.plist"}
			if unsafe {
				names = append(names, "apix.app/../outside")
			}
			for _, name := range names {
				header := &zip.FileHeader{Name: name}
				header.SetMode(0o755)
				entry, err := writer.CreateHeader(header)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := io.WriteString(entry, "fixture"); err != nil {
					t.Fatal(err)
				}
			}
			if err := errors.Join(writer.Close(), file.Close()); err != nil {
				t.Fatal(err)
			}
			err = unpack(t.Context(), archive, filepath.Join(dir, "staged.app"), bundle)
			if (err != nil) != unsafe {
				t.Fatalf("unpack returned %v", err)
			}
			if _, err := os.Stat(filepath.Join(dir, "outside")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("archive wrote outside the bundle: %v", err)
			}
		})
	}
}

func TestReplaceRestoresPreviousProgramAfterFailure(t *testing.T) {
	for _, phase := range []string{"apply", "restart", "success"} {
		t.Run(phase, func(t *testing.T) {
			dir := t.TempDir()
			target, previous := filepath.Join(dir, "apix"), filepath.Join(dir, "previous")
			if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
				t.Fatal(err)
			}
			fixtureErr := errors.New("fixture failure")
			err := replace(target, previous, func() error {
				if err := os.WriteFile(target, []byte("new"), 0o600); err != nil {
					return err
				}
				if phase == "apply" {
					return fixtureErr
				}
				return nil
			}, func() error {
				if phase == "restart" {
					return fixtureErr
				}
				return nil
			})
			want := "new"
			if phase != "success" {
				want = "old"
				if !errors.Is(err, fixtureErr) {
					t.Fatal(err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(target); err != nil || string(data) != want {
				t.Fatalf("program = %q, want %q; error %v", data, want, err)
			}
		})
	}
}

func TestDownloadReportsProgressAndClampsExcess(t *testing.T) {
	firstChunk := strings.Repeat("a", 4096)
	secondChunk := strings.Repeat("b", 4096)
	full := firstChunk + secondChunk
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		flusher := w.(http.Flusher)
		_, _ = io.WriteString(w, firstChunk)
		flusher.Flush()
		_, _ = io.WriteString(w, secondChunk)
		flusher.Flush()
	}))
	defer server.Close()

	asset := releaseAsset{
		URL:    server.URL,
		Size:   int64(len(full)),
		Digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(full))),
	}
	var events []InstallProgress
	path := filepath.Join(t.TempDir(), "update.zip")
	if err := download(t.Context(), server.Client(), asset, path, func(p InstallProgress) {
		events = append(events, p)
	}); err != nil {
		t.Fatal(err)
	}
	if len(events) < 3 {
		t.Fatalf("got %d progress events (%+v), want connecting + downloading updates", len(events), events)
	}
	if events[0].Stage != StageConnecting || events[0].Total != asset.Size {
		t.Fatalf("first event = %+v, want connecting with total %d", events[0], asset.Size)
	}
	if events[1].Stage != StageDownloading || events[1].Downloaded != 0 || events[1].Total != asset.Size {
		t.Fatalf("second event = %+v, want downloading 0/%d", events[1], asset.Size)
	}
	var prev int64
	for _, ev := range events[1:] {
		if ev.Stage != StageDownloading {
			t.Fatalf("unexpected stage during download: %+v", ev)
		}
		if ev.Downloaded < prev || ev.Downloaded > asset.Size {
			t.Fatalf("non-monotonic or out-of-range progress: %+v (prev %d)", ev, prev)
		}
		prev = ev.Downloaded
	}
	last := events[len(events)-1]
	if last.Downloaded != asset.Size || last.Fraction() != 1 {
		t.Fatalf("final download progress = %+v (fraction %v), want complete", last, last.Fraction())
	}

	// Excess bytes must clamp reported progress to asset.Size before rejecting the download.
	excessServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.(http.Flusher).Flush()
		_, _ = io.WriteString(w, full+"extra")
	}))
	defer excessServer.Close()
	excessAsset := asset
	excessAsset.URL = excessServer.URL
	var maxReported int64
	err := download(t.Context(), excessServer.Client(), excessAsset, filepath.Join(t.TempDir(), "excess.zip"), func(p InstallProgress) {
		if p.Downloaded > maxReported {
			maxReported = p.Downloaded
		}
	})
	if err == nil {
		t.Fatal("excess download unexpectedly succeeded")
	}
	if maxReported > asset.Size {
		t.Fatalf("reported downloaded %d exceeds asset size %d", maxReported, asset.Size)
	}
}

func TestInstallProgressFraction(t *testing.T) {
	for _, tc := range []struct {
		p    InstallProgress
		want float32
	}{
		{InstallProgress{}, 0},
		{InstallProgress{Downloaded: 10, Total: 0}, 0},
		{InstallProgress{Downloaded: -5, Total: 100}, 0},
		{InstallProgress{Downloaded: 25, Total: 100}, 0.25},
		{InstallProgress{Downloaded: 100, Total: 100}, 1},
		{InstallProgress{Downloaded: 150, Total: 100}, 1},
	} {
		if got := tc.p.Fraction(); got != tc.want {
			t.Errorf("%+v.Fraction() = %v, want %v", tc.p, got, tc.want)
		}
	}
}
