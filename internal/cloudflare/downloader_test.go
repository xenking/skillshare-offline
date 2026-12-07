package cloudflare

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestDownloadInOrderKeepsIndexOrder makes earlier segments finish last and
// checks the result is still in index order.
func TestDownloadInOrderKeepsIndexOrder(t *testing.T) {
	const n = 20
	paths, err := downloadInOrder(n, 10, func(idx int) (string, error) {
		time.Sleep(time.Duration(n-idx) * 2 * time.Millisecond)
		return fmt.Sprintf("seg_%02d", idx), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != n {
		t.Fatalf("got %d paths, want %d", len(paths), n)
	}
	for i, p := range paths {
		if want := fmt.Sprintf("seg_%02d", i); p != want {
			t.Fatalf("paths[%d] = %q, want %q (full: %v)", i, p, want, paths)
		}
	}
}

func TestDownloadInOrderSkipsEmpty(t *testing.T) {
	paths, err := downloadInOrder(5, 3, func(idx int) (string, error) {
		if idx%2 == 1 {
			return "", nil // nil playlist entry
		}
		return fmt.Sprint(idx), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(paths, ","); got != "0,2,4" {
		t.Errorf("got %q, want %q", got, "0,2,4")
	}
}

func TestDownloadInOrderReturnsError(t *testing.T) {
	boom := errors.New("boom")
	_, err := downloadInOrder(8, 4, func(idx int) (string, error) {
		if idx == 5 {
			return "", boom
		}
		return fmt.Sprint(idx), nil
	})
	if !errors.Is(err, boom) {
		t.Errorf("err = %v, want %v", err, boom)
	}
}

func TestDownloadInOrderRespectsConcurrency(t *testing.T) {
	var running, peak int32
	_, err := downloadInOrder(30, 4, func(idx int) (string, error) {
		cur := atomic.AddInt32(&running, 1)
		for {
			old := atomic.LoadInt32(&peak)
			if cur <= old || atomic.CompareAndSwapInt32(&peak, old, cur) {
				break
			}
		}
		time.Sleep(2 * time.Millisecond)
		atomic.AddInt32(&running, -1)
		return "x", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if peak > 4 {
		t.Errorf("peak concurrency %d, want <= 4", peak)
	}
}

// TestConcatenateSegmentsOrder checks that segments delivered out of order
// end up in playlist order in the joined file.
func TestConcatenateSegmentsOrder(t *testing.T) {
	dir := t.TempDir()
	const n = 12
	paths, err := downloadInOrder(n, 6, func(idx int) (string, error) {
		time.Sleep(time.Duration(n-idx) * time.Millisecond)
		p := filepath.Join(dir, fmt.Sprintf("seg_%05d.ts", idx))
		return p, os.WriteFile(p, []byte(fmt.Sprintf("[%02d]", idx)), 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	initPath := filepath.Join(dir, "init.mp4")
	if err := os.WriteFile(initPath, []byte("[init]"), 0o644); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(dir, "video.mp4")
	if err := concatenateSegments(append([]string{initPath}, paths...), out); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}

	var want strings.Builder
	want.WriteString("[init]")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&want, "[%02d]", i)
	}
	if string(got) != want.String() {
		t.Errorf("joined output out of order:\n got  %s\n want %s", got, want.String())
	}
}
