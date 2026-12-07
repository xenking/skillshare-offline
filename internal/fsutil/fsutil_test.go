package fsutil

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPartPath(t *testing.T) {
	for in, want := range map[string]string{
		"dir/01. Intro.mp4": "dir/01. Intro.part.mp4",
		"dir/archive.zip":   "dir/archive.part.zip",
		"dir/noext":         "dir/noext.part",
	} {
		if got := PartPath(in); got != want {
			t.Errorf("PartPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWriteAtomicSuccess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.mp4")
	err := WriteAtomic(path, func(tmp string) error {
		if tmp == path {
			t.Errorf("writer was given the final path")
		}
		return os.WriteFile(tmp, []byte("done"), 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "done" {
		t.Errorf("content = %q", b)
	}
	if _, err := os.Stat(PartPath(path)); !os.IsNotExist(err) {
		t.Errorf("temporary file left behind")
	}
}

func TestWriteAtomicFailureLeavesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.mp4")
	boom := errors.New("interrupted")
	err := WriteAtomic(path, func(tmp string) error {
		os.WriteFile(tmp, []byte("half"), 0o644)
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("partial file exists at final path")
	}
	if _, err := os.Stat(PartPath(path)); !os.IsNotExist(err) {
		t.Errorf("temporary file left behind")
	}
}

func TestWriteAtomicReplacesStalePart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.zip")
	os.WriteFile(PartPath(path), []byte("stale data from a crash"), 0o644)
	if err := CopyToFileAtomic(path, strings.NewReader("fresh")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "fresh" {
		t.Errorf("content = %q", b)
	}
}

type failingReader struct{ n int }

func (f *failingReader) Read(p []byte) (int, error) {
	if f.n == 0 {
		return 0, io.ErrUnexpectedEOF
	}
	f.n--
	return copy(p, "x"), nil
}

func TestCopyToFileAtomicFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.zip")
	if err := CopyToFileAtomic(path, &failingReader{n: 3}); err == nil {
		t.Fatal("expected error")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("partial file exists at final path")
	}
}

func TestIdleTimeoutReaderCancelsWhenStalled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pr, pw := io.Pipe()
	defer pw.Close()

	r := NewIdleTimeoutReader(pr, 50*time.Millisecond, cancel)
	defer r.Stop()
	go func() { pw.Write([]byte("a")) }()
	buf := make([]byte, 1)
	if _, err := r.Read(buf); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("stalled reader was not cancelled")
	}
}

func TestIdleTimeoutReaderSteadyDataNotCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pr, pw := io.Pipe()
	go func() {
		for i := 0; i < 10; i++ {
			time.Sleep(20 * time.Millisecond)
			pw.Write([]byte("a"))
		}
		pw.Close()
	}()
	// Total time (~200ms) is well past the idle timeout, but data keeps flowing.
	r := NewIdleTimeoutReader(pr, 100*time.Millisecond, cancel)
	defer r.Stop()
	if _, err := io.ReadAll(r); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != nil {
		t.Error("cancelled although data kept arriving")
	}
}
