package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestPlanRenames(t *testing.T) {
	tests := []struct {
		name     string
		existing []string
		wanted   []string
		want     map[string]string
	}{
		{
			name:     "lesson moved down",
			existing: []string{"01. Intro.mp4", "02. Setup.mp4"},
			wanted:   []string{"01. Welcome.mp4", "02. Intro.mp4", "03. Setup.mp4"},
			want:     map[string]string{"01. Intro.mp4": "02. Intro.mp4", "02. Setup.mp4": "03. Setup.mp4"},
		},
		{
			name:     "two lessons swapped",
			existing: []string{"01. A.mp4", "02. B.mp4"},
			wanted:   []string{"01. B.mp4", "02. A.mp4"},
			want:     map[string]string{"01. A.mp4": "02. A.mp4", "02. B.mp4": "01. B.mp4"},
		},
		{
			name:     "nothing to do",
			existing: []string{"01. A.mp4", "02. B.mp4"},
			wanted:   []string{"01. A.mp4", "02. B.mp4"},
			want:     map[string]string{},
		},
		{
			name:     "repeated title in class is left alone",
			existing: []string{"01. Practice.mp4"},
			wanted:   []string{"01. Intro.mp4", "02. Practice.mp4", "03. Practice.mp4"},
			want:     map[string]string{},
		},
		{
			name:     "two old files with the same title are left alone",
			existing: []string{"01. Intro.mp4", "05. Intro.mp4"},
			wanted:   []string{"01. Welcome.mp4", "02. Intro.mp4"},
			want:     map[string]string{},
		},
		{
			name:     "unfinished downloads and other files are ignored",
			existing: []string{"01. Intro.part.mp4", "notes.txt", "resources"},
			wanted:   []string{"02. Intro.mp4"},
			want:     map[string]string{},
		},
		{
			name:     "three-digit numbers",
			existing: []string{"99. Outro.mp4"},
			wanted:   []string{"100. Outro.mp4"},
			want:     map[string]string{"99. Outro.mp4": "100. Outro.mp4"},
		},
		{
			name:     "title containing a number and dot",
			existing: []string{"03. 2. Advanced.mp4"},
			wanted:   []string{"04. 2. Advanced.mp4"},
			want:     map[string]string{"03. 2. Advanced.mp4": "04. 2. Advanced.mp4"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := planRenames(tt.existing, tt.wanted)
			if len(got) != len(tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
			for k, v := range tt.want {
				if got[k] != v {
					t.Errorf("rename %q -> %q, want %q", k, got[k], v)
				}
			}
		})
	}
}

func TestReuseRenumberedVideos(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("01. A.mp4", "video A")
	write("02. B.mp4", "video B")
	write("03. C.mp4", "video C")

	// New order: B, A, then a new lesson, then C.
	wanted := []string{"01. B.mp4", "02. A.mp4", "03. New.mp4", "04. C.mp4"}
	done, err := reuseRenumberedVideos(dir, wanted)
	if err != nil {
		t.Fatal(err)
	}
	if len(done) != 3 {
		t.Errorf("renames = %v, want 3", done)
	}

	for name, content := range map[string]string{"01. B.mp4": "video B", "02. A.mp4": "video A", "04. C.mp4": "video C"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(b) != content {
			t.Errorf("%s = %q, %v; want %q", name, b, err, content)
		}
	}
	entries, _ := os.ReadDir(dir)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	if got := strings.Join(names, ","); got != "01. B.mp4,02. A.mp4,04. C.mp4" {
		t.Errorf("files = %s", got)
	}

	// Running again changes nothing.
	done, err = reuseRenumberedVideos(dir, wanted)
	if err != nil || len(done) != 0 {
		t.Errorf("second run: %v, %v; want no renames", done, err)
	}
}
