package cloudflare

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestDownloadInOrderKeepsIndexOrder makes earlier segments finish last and
// checks the result is still in index order.
func TestDownloadInOrderKeepsIndexOrder(t *testing.T) {
	const n = 20
	paths, err := downloadInOrder(context.Background(), n, 10, func(_ context.Context, idx int) (string, error) {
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
	paths, err := downloadInOrder(context.Background(), 5, 3, func(_ context.Context, idx int) (string, error) {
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
	_, err := downloadInOrder(context.Background(), 8, 4, func(_ context.Context, idx int) (string, error) {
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
	_, err := downloadInOrder(context.Background(), 30, 4, func(_ context.Context, idx int) (string, error) {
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
	paths, err := downloadInOrder(context.Background(), n, 6, func(_ context.Context, idx int) (string, error) {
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

// TestDownloadInOrderStopsAfterError checks that a failure cancels the other
// downloads and stops new ones from starting.
func TestDownloadInOrderStopsAfterError(t *testing.T) {
	var started int32
	boom := errors.New("boom")
	start := time.Now()
	_, err := downloadInOrder(context.Background(), 100, 4, func(ctx context.Context, idx int) (string, error) {
		atomic.AddInt32(&started, 1)
		if idx == 0 {
			return "", boom
		}
		select {
		case <-ctx.Done(): // cancelled because index 0 failed
			return "", ctx.Err()
		case <-time.After(5 * time.Second):
			return "late", nil
		}
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("took %s; running downloads were not cancelled", elapsed)
	}
	if n := atomic.LoadInt32(&started); n > 10 {
		t.Errorf("%d downloads started after the failure; want new ones to stop", n)
	}
}

// TestDownloadInOrderStopsOnCancel simulates Ctrl+C partway through.
func TestDownloadInOrderStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var started int32
	done := make(chan error, 1)
	go func() {
		_, err := downloadInOrder(ctx, 100, 2, func(ctx context.Context, idx int) (string, error) {
			atomic.AddInt32(&started, 1)
			<-ctx.Done()
			return "", ctx.Err()
		})
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("downloadInOrder did not return after cancel (blocked waiting for a slot?)")
	}
	if n := atomic.LoadInt32(&started); n > 4 {
		t.Errorf("%d downloads started; want at most the concurrency limit", n)
	}
}

func TestCheckFFmpegMissing(t *testing.T) {
	old := ffmpegBinary
	ffmpegBinary = "definitely-not-a-real-ffmpeg-binary"
	defer func() { ffmpegBinary = old }()
	if err := CheckFFmpeg(); err == nil {
		t.Error("expected an error for a missing ffmpeg")
	}
}

// TestMergeAudioVideoCancel uses a fake ffmpeg that hangs, and checks that
// cancelling the context stops it.
func TestMergeAudioVideoCancel(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as a fake ffmpeg")
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "fake-ffmpeg")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := ffmpegBinary
	ffmpegBinary = fake
	defer func() { ffmpegBinary = old }()

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := mergeAudioVideo(ctx, "v.mp4", "a.mp4", filepath.Join(dir, "out.mp4"))
	if err == nil {
		t.Fatal("expected an error")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("ffmpeg kept running for %s after cancel", elapsed)
	}
}

// TestMergeAudioVideoReal merges a tiny generated clip with real ffmpeg.
func TestMergeAudioVideoReal(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	video := filepath.Join(dir, "video.mp4")
	audio := filepath.Join(dir, "audio.mp4")
	gen := func(out string, args ...string) {
		cmd := exec.Command("ffmpeg", append(append([]string{"-y", "-loglevel", "error"}, args...), out)...)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("cannot generate test media: %v\n%s", err, b)
		}
	}
	gen(video, "-f", "lavfi", "-i", "color=c=black:s=64x64:d=1", "-c:v", "mpeg4")
	gen(audio, "-f", "lavfi", "-i", "anullsrc=r=44100:cl=mono", "-t", "1", "-c:a", "aac")

	// Merge into a .part.mp4 name, as DownloadVideo does.
	out := filepath.Join(dir, "01. Intro.part.mp4")
	if err := mergeAudioVideo(context.Background(), video, audio, out); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(out); err != nil || fi.Size() == 0 {
		t.Fatalf("merged file missing or empty: %v", err)
	}
}
