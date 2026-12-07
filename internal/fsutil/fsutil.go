// Package fsutil has helpers for writing downloads safely.
package fsutil

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// PartPath returns the temporary path used while path is being written.
// The original extension is kept at the end (video.part.mp4) so tools that
// pick a format from the file name, like ffmpeg, still work.
func PartPath(path string) string {
	ext := filepath.Ext(path)
	return strings.TrimSuffix(path, ext) + ".part" + ext
}

// WriteAtomic writes a file by calling write with the path of a temporary
// file next to path, then renaming it into place. If write fails, the
// temporary file is removed and path is left untouched, so a file that
// exists at path is always complete.
func WriteAtomic(path string, write func(tmpPath string) error) error {
	tmp := PartPath(path)
	_ = os.Remove(tmp) // leftover from an earlier interrupted run

	if err := write(tmp); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// CopyToFileAtomic copies r into a new file at path using WriteAtomic.
func CopyToFileAtomic(path string, r io.Reader) error {
	return WriteAtomic(path, func(tmp string) error {
		f, err := os.Create(tmp)
		if err != nil {
			return err
		}
		if _, err := io.Copy(f, r); err != nil {
			f.Close()
			return err
		}
		return f.Close()
	})
}

// IdleTimeoutReader calls cancel if no data arrives from r for longer than
// timeout. Use it with a request context so a stalled transfer is aborted
// without putting a limit on how long a large, steady download can take.
type IdleTimeoutReader struct {
	r     io.Reader
	timer *time.Timer
	d     time.Duration
	once  sync.Once
}

// NewIdleTimeoutReader starts the idle timer immediately. Call Stop when done.
func NewIdleTimeoutReader(r io.Reader, timeout time.Duration, cancel context.CancelFunc) *IdleTimeoutReader {
	return &IdleTimeoutReader{r: r, d: timeout, timer: time.AfterFunc(timeout, cancel)}
}

func (t *IdleTimeoutReader) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if n > 0 {
		t.timer.Reset(t.d)
	}
	return n, err
}

// Stop stops the idle timer.
func (t *IdleTimeoutReader) Stop() {
	t.once.Do(func() { t.timer.Stop() })
}
