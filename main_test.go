package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xenking/skillshare-offline/internal/fsutil"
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
