package skillshare

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestIsSkillshareURL(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://www.skillshare.com/en/classes/x/1":       true,
		"https://api.skillshare.com/sessions/1/stream":    true,
		"https://skillshare.com/":                         true,
		"https://SKILLSHARE.com/":                         true,
		"https://api.skillshare.com:443/x":                true,
		"http://www.skillshare.com/":                      false, // plain http
		"https://skillshare.com.evil.net/":                false,
		"https://notskillshare.com/":                      false,
		"https://evil.net/?u=https://www.skillshare.com/": false,
		"https://www.skillshare.com@evil.net/":            false,
		"https://user:pass@www.skillshare.com/":           false,
		"https://s3.amazonaws.com/skillshare/file.zip":    false,
		"/sessions/1/stream":                              false, // relative
		"":                                                false,
		"://bad":                                          false,
	} {
		if got := IsSkillshareURL(raw); got != want {
			t.Errorf("IsSkillshareURL(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestSetCookieIfSafe(t *testing.T) {
	req, _ := http.NewRequest("GET", "https://api.skillshare.com/classes/1", nil)
	SetCookieIfSafe(req, "session=secret")
	if req.Header.Get("Cookie") != "session=secret" {
		t.Error("cookie not set for Skillshare URL")
	}

	req, _ = http.NewRequest("GET", "https://files.example.net/a.zip", nil)
	req.Header.Set("Cookie", "leftover=1")
	SetCookieIfSafe(req, "session=secret")
	if got := req.Header.Get("Cookie"); got != "" {
		t.Errorf("cookie sent to another host: %q", got)
	}
}

// recordingServer is one TLS test server that answers for every host name,
// recording the Cookie header it received per host.
type recordingServer struct {
	*httptest.Server
	mu      sync.Mutex
	cookies map[string]string
}

func newRecordingServer(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) (*recordingServer, *http.Transport) {
	rs := &recordingServer{cookies: map[string]string{}}
	rs.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rs.mu.Lock()
		rs.cookies[r.Host] = r.Header.Get("Cookie")
		rs.mu.Unlock()
		handler(w, r)
	}))
	t.Cleanup(rs.Close)

	// Route every host name to the test server, and accept its test
	// certificate (test only).
	addr := rs.Listener.Addr().String()
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}
	return rs, tr
}

func (rs *recordingServer) cookieFor(host string) (string, bool) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	c, ok := rs.cookies[host]
	return c, ok
}

// TestCheckRedirectDropsCookie: Skillshare redirects an attachment to a
// storage host. The cookie must reach Skillshare but not the storage host.
func TestCheckRedirectDropsCookie(t *testing.T) {
	rs, tr := newRecordingServer(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.Host, "skillshare.com") {
			http.Redirect(w, r, "https://storage.example.net/file.zip?sig=abc", http.StatusFound)
			return
		}
		w.Write([]byte("file"))
	})
	client := &http.Client{Transport: tr, CheckRedirect: CheckRedirect}

	req, _ := http.NewRequest("GET", "https://www.skillshare.com/attachments/1", nil)
	SetCookieIfSafe(req, "session=secret")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	if c, _ := rs.cookieFor("www.skillshare.com"); c != "session=secret" {
		t.Errorf("Skillshare got cookie %q, want session=secret", c)
	}
	c, ok := rs.cookieFor("storage.example.net")
	if !ok {
		t.Fatal("redirect target was never requested")
	}
	if c != "" {
		t.Errorf("cookie leaked to redirect target: %q", c)
	}
}

// TestClientDoesNotSendCookiesToOtherHosts: the API hands back a stream link
// on another host. The client must request it without the session cookies.
func TestClientDoesNotSendCookiesToOtherHosts(t *testing.T) {
	rs, tr := newRecordingServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"url":"https://videodelivery.net/0123456789abcdef0123456789abcdef/manifest/video.m3u8"}`))
	})
	c := NewClient("session=secret")
	c.httpClient.Transport = tr

	if _, err := c.GetVideoStreamURL(context.Background(), "https://stream.example.net/sessions/1/stream"); err != nil {
		t.Fatal(err)
	}
	if got, _ := rs.cookieFor("stream.example.net"); got != "" {
		t.Errorf("cookie sent to non-Skillshare stream host: %q", got)
	}

	if _, err := c.GetVideoStreamURL(context.Background(), "/sessions/1/stream"); err != nil {
		t.Fatal(err)
	}
	if got, _ := rs.cookieFor("api.skillshare.com"); got != "session=secret" {
		t.Errorf("Skillshare API got cookie %q, want session=secret", got)
	}
}

// TestStreamErrorDoesNotIncludeBody: the error for an unrecognised stream
// response must not repeat the response, which may hold private data.
func TestStreamErrorDoesNotIncludeBody(t *testing.T) {
	_, tr := newRecordingServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"email":"someone@example.com","note":"nothing useful"}`))
	})
	c := NewClient("session=secret")
	c.httpClient.Transport = tr

	_, err := c.GetVideoStreamURL(context.Background(), "/sessions/1/stream")
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), "someone@example.com") || strings.Contains(err.Error(), "nothing useful") {
		t.Errorf("error repeats the response body: %q", err)
	}
}
