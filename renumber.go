package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
)

// videoNameRe matches a saved lesson video: "NN. Title.mp4".
var videoNameRe = regexp.MustCompile(`^(\d+)\. (.+)\.mp4$`)

// videoFilename is the name a lesson's video is saved under.
func videoFilename(number int, safeTitle string) string {
	return fmt.Sprintf("%02d. %s.mp4", number, safeTitle)
}

// planRenames works out which already-downloaded videos only need a new
// number, for example after a class's lesson order changed. It returns a
// map of old name -> new name.
//
// To avoid ever giving a video the wrong name, a file is renamed only when:
//   - the lesson's file doesn't exist yet,
//   - no other lesson in the class has the same title, and
//   - exactly one existing video has that title.
//
// A rename never replaces an existing file: each target is a missing
// lesson file, and each source has a title only that lesson uses.
func planRenames(existing, wanted []string) map[string]string {
	titleOf := func(name string) (string, bool) {
		m := videoNameRe.FindStringSubmatch(name)
		if m == nil {
			return "", false
		}
		return m[2], true
	}

	have := map[string]bool{}
	byTitle := map[string][]string{}
	for _, name := range existing {
		have[name] = true
		if title, ok := titleOf(name); ok {
			byTitle[title] = append(byTitle[title], name)
		}
	}

	wantedTitles := map[string]int{}
	for _, name := range wanted {
		if title, ok := titleOf(name); ok {
			wantedTitles[title]++
		}
	}

	renames := map[string]string{}
	for _, name := range wanted {
		title, ok := titleOf(name)
		if !ok || have[name] || wantedTitles[title] != 1 {
			continue
		}
		if candidates := byTitle[title]; len(candidates) == 1 {
			renames[candidates[0]] = name
		}
	}
	return renames
}

// reuseRenumberedVideos renames videos in dir that were saved under another
// lesson number, so they aren't downloaded again. It returns the renames it
// made as "old -> new" lines.
func reuseRenumberedVideos(dir string, wanted []string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var existing []string
	for _, e := range entries {
		if e.Type().IsRegular() {
			existing = append(existing, e.Name())
		}
	}

	var done []string
	plan := planRenames(existing, wanted)
	olds := make([]string, 0, len(plan))
	for old := range plan {
		olds = append(olds, old)
	}
	sort.Strings(olds)
	for _, old := range olds {
		target := filepath.Join(dir, plan[old])
		if _, err := os.Lstat(target); err == nil {
			continue // appeared meanwhile; never overwrite
		}
		if err := os.Rename(filepath.Join(dir, old), target); err != nil {
			return done, err
		}
		done = append(done, old+" -> "+plan[old])
	}
	return done, nil
}
