package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xenking/skillshare-offline/internal/cloudflare"
	"github.com/xenking/skillshare-offline/internal/fsutil"
	"github.com/xenking/skillshare-offline/internal/redact"
	"github.com/xenking/skillshare-offline/internal/skillshare"
)

func TestDownloadFileSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("zip-bytes"))
	}))
	defer srv.Close()

	out := filepath.Join(t.TempDir(), "res.zip")
	if err := downloadFile(context.Background(), srv.URL, out, ""); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(out); string(b) != "zip-bytes" {
		t.Errorf("content = %q", b)
	}
	assertNotExist(t, fsutil.PartPath(out))
}

func TestDownloadFileHTTPErrorLeavesNothing(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()

	out := filepath.Join(t.TempDir(), "res.zip")
	if err := downloadFile(context.Background(), srv.URL, out, ""); err == nil {
		t.Fatal("expected error")
	}
	assertNotExist(t, out)
	assertNotExist(t, fsutil.PartPath(out))
}

// TestDownloadFileTruncatedLeavesNothing: the server promises more bytes than
// it sends and drops the connection, like a network failure mid-download.
func TestDownloadFileTruncatedLeavesNothing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000")
		w.Write([]byte("only part of it"))
	}))
	defer srv.Close()

	out := filepath.Join(t.TempDir(), "res.zip")
	if err := downloadFile(context.Background(), srv.URL, out, ""); err == nil {
		t.Fatal("expected error for truncated body")
	}
	assertNotExist(t, out)
	assertNotExist(t, fsutil.PartPath(out))
}

func TestDownloadFileStalled(t *testing.T) {
	old := resourceIdleTimeout
	resourceIdleTimeout = 100 * time.Millisecond
	defer func() { resourceIdleTimeout = old }()

	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000")
		w.Write([]byte("start"))
		w.(http.Flusher).Flush()
		select { // then send nothing more
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)

	out := filepath.Join(t.TempDir(), "res.zip")
	start := time.Now()
	err := downloadFile(context.Background(), srv.URL, out, "")
	if err == nil || !strings.Contains(err.Error(), "stalled") {
		t.Fatalf("err = %v, want a stall error", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("took %s to give up", elapsed)
	}
	assertNotExist(t, out)
}

func TestDownloadFileCancelled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000")
		w.Write([]byte("start"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	out := filepath.Join(t.TempDir(), "res.zip")
	if err := downloadFile(ctx, srv.URL, out, ""); err == nil {
		t.Fatal("expected error")
	}
	assertNotExist(t, out)
}

func TestSummaryError(t *testing.T) {
	if err := summaryError(0, 10, 0); err != nil {
		t.Errorf("all succeeded: err = %v, want nil", err)
	}
	if err := summaryError(2, 10, 0); err == nil || !strings.Contains(err.Error(), "2 of 10 videos failed") {
		t.Errorf("video failures: err = %v", err)
	}
	if err := summaryError(0, 0, 3); err == nil || !strings.Contains(err.Error(), "3 resources failed") {
		t.Errorf("resource failures: err = %v", err)
	}
	if err := summaryError(1, 5, 1); err == nil || !strings.Contains(err.Error(), "1 of 5 videos failed, 1 resources failed") {
		t.Errorf("both: err = %v", err)
	}
}

func assertNotExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("%s should not exist", filepath.Base(path))
	}
}

// TestDownloadFileCookieOnlyToSkillshare checks that resource downloads send
// the session cookies to Skillshare, but not to other hosts or after a
// redirect to another host.
func TestDownloadFileCookieOnlyToSkillshare(t *testing.T) {
	var mu sync.Mutex
	got := map[string]string{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got[r.Host] = r.Header.Get("Cookie")
		mu.Unlock()
		if r.Host == "www.skillshare.com" && r.URL.Path == "/redirect" {
			http.Redirect(w, r, "https://storage.example.net/b.zip", http.StatusFound)
			return
		}
		w.Write([]byte("data"))
	}))
	defer srv.Close()

	addr := srv.Listener.Addr().String()
	old := resourceHTTPClient
	resourceHTTPClient = newResourceHTTPClient(&http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // test certificate
	})
	defer func() { resourceHTTPClient = old }()

	dir := t.TempDir()
	dl := func(url, name string) {
		t.Helper()
		if err := downloadFile(context.Background(), url, filepath.Join(dir, name), "session=secret"); err != nil {
			t.Fatalf("%s: %v", url, err)
		}
	}
	dl("https://www.skillshare.com/a.zip", "a.zip")
	dl("https://cdn.example.net/c.zip", "c.zip")
	dl("https://www.skillshare.com/redirect", "b.zip")

	mu.Lock()
	defer mu.Unlock()
	if got["www.skillshare.com"] != "session=secret" {
		t.Errorf("Skillshare got cookie %q, want session=secret", got["www.skillshare.com"])
	}
	if c := got["cdn.example.net"]; c != "" {
		t.Errorf("cookie sent to other host: %q", c)
	}
	if c, ok := got["storage.example.net"]; !ok || c != "" {
		t.Errorf("redirect target: requested=%v cookie=%q, want requested with no cookie", ok, c)
	}
}

// TestDownloadFileErrorRedacted checks that signed links in a failing
// resource URL are hidden when the error is printed.
func TestDownloadFileErrorRedacted(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close() // nothing listens now, so the request fails

	err = downloadFile(context.Background(), "http://"+addr+"/f.zip?X-Amz-Signature=topsecret", filepath.Join(t.TempDir(), "f.zip"), "")
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "topsecret") {
		t.Skip("error message no longer contains the URL; nothing to redact")
	}
	if msg := redact.Error(err).Error(); strings.Contains(msg, "topsecret") {
		t.Errorf("signature still visible: %q", msg)
	}
}

func TestResourceFilename(t *testing.T) {
	tests := []struct{ title, url, want string }{
		{"Brushes.zip", "https://x.test/a.abr", "Brushes.zip"},
		{"Brushes", "https://x.test/files/brushes.ZIP?sig=a.b/c", "Brushes.zip"},
		{"Workbook", "https://x.test/download?file=book.pdf", "Workbook"},
		{"Notes", "https://x.test/notes.p%2Fdf", "Notes"},
		{"Weird", "https://x.test/f.this-is-not-an-extension", "Weird"},
		{"CON", "https://x.test/c.pdf", "_CON.pdf"},
		{"", "https://x.test/file.pdf", "untitled.pdf"},
		{"Bad url", "://", "Bad url"},
	}
	for _, tt := range tests {
		if got := resourceFilename(tt.title, tt.url); got != tt.want {
			t.Errorf("resourceFilename(%q, %q) = %q, want %q", tt.title, tt.url, got, tt.want)
		}
	}
}

func TestFormatQualities(t *testing.T) {
	out := formatQualities("Intro", []cloudflare.Resolution{
		{Name: "1080p", Resolution: "1920x1080", Bandwidth: 5_000_000},
		{Name: "720p", Resolution: "1280x720", Bandwidth: 2_500_000},
	})
	for _, want := range []string{`"Intro"`, "1080p", "1920x1080", "5.0 Mbps", "720p", "--quality"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if !strings.Contains(formatQualities("X", nil), "none listed") {
		t.Error("empty list not reported")
	}
}

// TestListQualitiesEndToEnd runs --list-qualities against a local server
// standing in for both the Skillshare API and the video CDN.
func TestListQualitiesEndToEnd(t *testing.T) {
	const uid = "0123456789abcdef0123456789abcdef"
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Host == "api.skillshare.com" && r.URL.Path == "/sessions/2/stream":
			w.Write([]byte(`{"url":"https://videodelivery.net/` + uid + `/manifest/video.m3u8"}`))
		case r.Host == "videodelivery.net" && r.URL.Path == "/"+uid+"/manifest/video.m3u8":
			w.Write([]byte("#EXTM3U\n" +
				"#EXT-X-STREAM-INF:BANDWIDTH=800000,RESOLUTION=640x360\nstream_360.m3u8\n" +
				"#EXT-X-STREAM-INF:BANDWIDTH=5000000,RESOLUTION=1920x1080\nstream_1080.m3u8\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	addr := srv.Listener.Addr().String()
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // test certificate
	}
	client := skillshare.NewClient("session=secret", skillshare.WithTransport(tr))
	downloader := cloudflare.NewDownloader(cloudflare.Options{HTTPClient: &http.Client{Transport: tr}})
	defer downloader.Close()

	lessons := []skillshare.Lesson{
		{Title: "Welcome (no video)"},
		{Title: "Getting started", StreamURL: "/sessions/2/stream"},
	}
	var out strings.Builder
	if err := listQualities(context.Background(), &out, client, downloader, lessons); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	i1080, i360 := strings.Index(got, "1080p"), strings.Index(got, "360p")
	if i1080 < 0 || i360 < 0 || i1080 > i360 {
		t.Errorf("want 1080p listed before 360p:\n%s", got)
	}
	if !strings.Contains(got, `"Getting started"`) {
		t.Errorf("should name the lesson it checked:\n%s", got)
	}

	if err := listQualities(context.Background(), &out, client, downloader, lessons[:1]); err == nil {
		t.Error("expected an error when no lesson has a video")
	}
}

func TestConfigFlagsAndValidate(t *testing.T) {
	parse := func(args ...string) (Config, error) {
		var c Config
		fs := c.Flags()
		fs.SetOutput(io.Discard)
		if err := fs.Parse(args); err != nil {
			return c, err
		}
		return c, c.validate()
	}

	c, err := parse("--url", "https://www.skillshare.com/en/classes/x/1")
	if err != nil {
		t.Fatal(err)
	}
	if c.ParallelVideos != 2 || c.ParallelSegments != 4 {
		t.Errorf("defaults = %d videos x %d segments, want 2 x 4", c.ParallelVideos, c.ParallelSegments)
	}
	if c.ParallelVideos*c.ParallelSegments > 10 {
		t.Errorf("default connections = %d, want a modest number", c.ParallelVideos*c.ParallelSegments)
	}

	c, err = parse("-c", "u", "--parallel-videos", "1", "--parallel-segments", "16", "-q", "720p")
	if err != nil || c.ParallelVideos != 1 || c.ParallelSegments != 16 {
		t.Errorf("custom values: %+v, %v", c, err)
	}

	bad := map[string][]string{
		"no url":            {},
		"videos too low":    {"-c", "u", "--parallel-videos", "0"},
		"videos too high":   {"-c", "u", "--parallel-videos", "9"},
		"segments too high": {"-c", "u", "--parallel-segments", "17"},
		"segments negative": {"-c", "u", "--parallel-segments", "-1"},
		"bad quality":       {"-c", "u", "-q", "hd"},
		"nothing to do":     {"-c", "u", "--skip-videos", "--skip-resources"},
		"not a number":      {"-c", "u", "--parallel-videos", "two"},
	}
	for name, args := range bad {
		if _, err := parse(args...); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

// TestParallelSegmentsLimit checks the downloader never runs more segment
// downloads at once than asked.
func TestParallelSegmentsLimit(t *testing.T) {
	var mu sync.Mutex
	running, peak := 0, 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const uid = "0123456789abcdef0123456789abcdef"
		switch {
		case r.URL.Path == "/"+uid+"/manifest/video.m3u8":
			w.Write([]byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1,RESOLUTION=640x360\ns.m3u8\n"))
		case r.URL.Path == "/"+uid+"/manifest/s.m3u8":
			var b strings.Builder
			b.WriteString("#EXTM3U\n#EXT-X-TARGETDURATION:1\n")
			for i := 0; i < 24; i++ {
				fmt.Fprintf(&b, "#EXTINF:1,\nseg%d.ts\n", i)
			}
			b.WriteString("#EXT-X-ENDLIST\n")
			w.Write([]byte(b.String()))
		default:
			mu.Lock()
			running++
			if running > peak {
				peak = running
			}
			mu.Unlock()
			time.Sleep(10 * time.Millisecond)
			mu.Lock()
			running--
			mu.Unlock()
			w.Write([]byte("x"))
		}
	}))
	defer srv.Close()

	addr := srv.Listener.Addr().String()
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // test certificate
	}}
	d := cloudflare.NewDownloader(cloudflare.Options{HTTPClient: client, SegmentConcurrency: 3})
	defer d.Close()

	out := filepath.Join(t.TempDir(), "v.mp4")
	if _, err := d.DownloadVideo(context.Background(), "https://videodelivery.net/0123456789abcdef0123456789abcdef/manifest/video.m3u8", out, 0); err != nil {
		t.Fatal(err)
	}
	if peak > 3 {
		t.Errorf("peak parallel segment downloads = %d, want <= 3", peak)
	}
	if peak < 2 {
		t.Errorf("peak = %d; downloads don't seem to run in parallel at all", peak)
	}
}
