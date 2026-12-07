package cloudflare

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const testUID = "0123456789abcdef0123456789abcdef"

// fakeCDN serves fixed files over TLS for any host name, like a stand-in
// for Cloudflare Stream.
type fakeCDN struct {
	*httptest.Server
	mu       sync.Mutex
	files    map[string][]byte
	delays   map[string]time.Duration
	requests []string
}

func newFakeCDN(t *testing.T) *fakeCDN {
	t.Helper()
	cdn := &fakeCDN{files: map[string][]byte{}, delays: map[string]time.Duration{}}
	cdn.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cdn.mu.Lock()
		body, ok := cdn.files[r.URL.Path]
		delay := cdn.delays[r.URL.Path]
		cdn.requests = append(cdn.requests, r.URL.Path)
		cdn.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		time.Sleep(delay)
		w.Write(body)
	}))
	t.Cleanup(cdn.Close)
	return cdn
}

func (c *fakeCDN) add(path string, body []byte) { c.files[path] = body }

func (c *fakeCDN) requested(prefix string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, p := range c.requests {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

// client returns an http.Client that sends every request to the fake CDN
// and trusts its test certificate.
func (c *fakeCDN) client() *http.Client {
	addr := c.Listener.Addr().String()
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // test certificate
	}}
}

func manifestURL() string {
	return "https://videodelivery.net/" + testUID + "/manifest/video.m3u8"
}

// addVideoOnly serves a master playlist with a 360p and a 720p stream, no
// separate audio. Segment i of each stream contains "<height>:<i>|".
func (c *fakeCDN) addVideoOnly(segments int) {
	c.add("/"+testUID+"/manifest/video.m3u8", []byte("#EXTM3U\n"+
		"#EXT-X-STREAM-INF:BANDWIDTH=800000,RESOLUTION=640x360\nstream_360.m3u8\n"+
		"#EXT-X-STREAM-INF:BANDWIDTH=2500000,RESOLUTION=1280x720\nstream_720.m3u8\n"))
	for _, h := range []int{360, 720} {
		var pl strings.Builder
		pl.WriteString("#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:1\n#EXT-X-PLAYLIST-TYPE:VOD\n")
		fmt.Fprintf(&pl, "#EXT-X-MAP:URI=\"%s/v%d/init.mp4\"\n", testUID, h)
		c.add(fmt.Sprintf("/%s/v%d/init.mp4", testUID, h), []byte(fmt.Sprintf("init%d|", h)))
		for i := 0; i < segments; i++ {
			fmt.Fprintf(&pl, "#EXTINF:1.0,\n%s/v%d/seg_%d.m4s\n", testUID, h, i)
			p := fmt.Sprintf("/%s/v%d/seg_%d.m4s", testUID, h, i)
			c.add(p, []byte(fmt.Sprintf("%d:%d|", h, i)))
			c.delays[p] = time.Duration(segments-i) * 3 * time.Millisecond // early ones finish last
		}
		pl.WriteString("#EXT-X-ENDLIST\n")
		c.add(fmt.Sprintf("/%s/manifest/stream_%d.m3u8", testUID, h), []byte(pl.String()))
	}
}

func expectedVideoOnly(h, segments int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "init%d|", h)
	for i := 0; i < segments; i++ {
		fmt.Fprintf(&b, "%d:%d|", h, i)
	}
	return b.String()
}

func assertNoLeftovers(t *testing.T, dir string) {
	t.Helper()
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".segments_") || strings.Contains(e.Name(), ".part") {
			t.Errorf("leftover temporary file or folder: %s", e.Name())
		}
	}
}

func TestDownloadVideoEndToEnd(t *testing.T) {
	cdn := newFakeCDN(t)
	cdn.addVideoOnly(8)
	d := NewDownloader(Options{HTTPClient: cdn.client(), SegmentConcurrency: 4})
	defer d.Close()

	dir := t.TempDir()
	out := filepath.Join(dir, "01. Intro.mp4")

	t.Run("best quality by default", func(t *testing.T) {
		res, err := d.DownloadVideo(context.Background(), manifestURL(), out, 0)
		if err != nil {
			t.Fatal(err)
		}
		if res != "1280x720" {
			t.Errorf("resolution = %q, want 1280x720", res)
		}
		got, _ := os.ReadFile(out)
		if string(got) != expectedVideoOnly(720, 8) {
			t.Errorf("content = %q\nwant      %q", got, expectedVideoOnly(720, 8))
		}
		assertNoLeftovers(t, dir)
	})

	t.Run("quality ceiling", func(t *testing.T) {
		out360 := filepath.Join(dir, "02. Intro.mp4")
		res, err := d.DownloadVideo(context.Background(), manifestURL(), out360, 480)
		if err != nil {
			t.Fatal(err)
		}
		if res != "640x360" {
			t.Errorf("resolution = %q, want 640x360", res)
		}
		got, _ := os.ReadFile(out360)
		if string(got) != expectedVideoOnly(360, 8) {
			t.Errorf("content = %q", got)
		}
	})
}

func TestDownloadVideoFailureLeavesNothing(t *testing.T) {
	cdn := newFakeCDN(t)
	cdn.addVideoOnly(6)
	delete(cdn.files, "/"+testUID+"/v720/seg_3.m4s") // one segment is missing

	d := NewDownloader(Options{HTTPClient: cdn.client()})
	defer d.Close()

	dir := t.TempDir()
	out := filepath.Join(dir, "01. Intro.mp4")
	if _, err := d.DownloadVideo(context.Background(), manifestURL(), out, 0); err == nil {
		t.Fatal("expected an error for the missing segment")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Error("a file was saved although the download failed")
	}
	assertNoLeftovers(t, dir)
}

func TestGetAvailableResolutionsEndToEnd(t *testing.T) {
	cdn := newFakeCDN(t)
	cdn.addVideoOnly(1)
	d := NewDownloader(Options{HTTPClient: cdn.client()})
	defer d.Close()

	res, err := d.GetAvailableResolutions(context.Background(), manifestURL())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range res {
		names = append(names, r.Name)
	}
	if got := strings.Join(names, ","); got != "720p,360p" {
		t.Errorf("got %s, want 720p,360p", got)
	}
}

// TestDownloadVideoWithAudioRealFFmpeg serves a real fMP4 HLS stream with a
// separate audio track (as Cloudflare does) and checks the saved file has
// both video and audio.
func TestDownloadVideoWithAudioRealFFmpeg(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}

	src := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("ffmpeg", append([]string{"-loglevel", "error"}, args...)...)
		cmd.Dir = src
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("cannot generate test stream: %v\n%s", err, b)
		}
	}
	run("-f", "lavfi", "-i", "testsrc=d=2:s=320x180:r=25", "-an", "-c:v", "libx264", "-g", "12",
		"-f", "hls", "-hls_time", "0.5", "-hls_segment_type", "fmp4", "-hls_playlist_type", "vod",
		"-hls_fmp4_init_filename", "v_init.mp4", "-hls_segment_filename", "v_%d.m4s", "v.m3u8")
	run("-f", "lavfi", "-i", "sine=d=2", "-vn", "-c:a", "aac",
		"-f", "hls", "-hls_time", "0.5", "-hls_segment_type", "fmp4", "-hls_playlist_type", "vod",
		"-hls_fmp4_init_filename", "a_init.mp4", "-hls_segment_filename", "a_%d.m4s", "a.m3u8")

	cdn := newFakeCDN(t)
	entries, _ := os.ReadDir(src)
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		switch e.Name() {
		case "v.m3u8":
			cdn.add("/"+testUID+"/manifest/stream_v.m3u8", b)
		case "a.m3u8":
			cdn.add("/"+testUID+"/manifest/stream_a.m3u8", b)
		default:
			cdn.add("/"+e.Name(), b) // segment links in the playlists are relative to the host root
		}
	}
	cdn.add("/"+testUID+"/manifest/video.m3u8", []byte("#EXTM3U\n"+
		"#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"aud\",NAME=\"English\",DEFAULT=YES,URI=\"stream_a.m3u8\"\n"+
		"#EXT-X-STREAM-INF:BANDWIDTH=300000,RESOLUTION=320x180,CODECS=\"avc1.64000d,mp4a.40.2\",AUDIO=\"aud\"\n"+
		"stream_v.m3u8\n"))

	d := NewDownloader(Options{HTTPClient: cdn.client()})
	defer d.Close()

	dir := t.TempDir()
	out := filepath.Join(dir, "01. Intro.mp4")
	res, err := d.DownloadVideo(context.Background(), manifestURL(), out, 0)
	if err != nil {
		t.Fatal(err)
	}
	if res != "320x180" {
		t.Errorf("resolution = %q", res)
	}
	if !cdn.requested("/a_") {
		t.Fatal("audio track was never downloaded")
	}
	assertNoLeftovers(t, dir)

	probe, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_type:format=duration",
		"-of", "default=nw=1", out).Output()
	if err != nil {
		t.Fatalf("ffprobe: %v", err)
	}
	info := string(probe)
	if !strings.Contains(info, "codec_type=video") || !strings.Contains(info, "codec_type=audio") {
		t.Errorf("saved file should have video and audio streams, ffprobe says:\n%s", info)
	}
	for _, line := range strings.Split(info, "\n") {
		if v, ok := strings.CutPrefix(line, "duration="); ok {
			if dur, _ := strconv.ParseFloat(v, 64); dur < 1.5 || dur > 2.5 {
				t.Errorf("duration = %s, want about 2s", v)
			}
		}
	}
}

func TestExtractBaseURLAndUID(t *testing.T) {
	base, uid, err := extractBaseURLAndUID("https://customer-abc.cloudflarestream.com/" + testUID + "/manifest/video.m3u8?x=1")
	if err != nil || base != "https://customer-abc.cloudflarestream.com" || uid != testUID {
		t.Errorf("got %q, %q, %v", base, uid, err)
	}
	if _, _, err := extractBaseURLAndUID("https://example.com/video.mp4"); err == nil {
		t.Error("expected an error for a non-manifest URL")
	}
}
