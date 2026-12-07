package cloudflare

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/grafov/m3u8"
)

func TestParseQuality(t *testing.T) {
	good := map[string]int{
		"": 0, "best": 0, "BEST": 0,
		"1080p": 1080, "1080P": 1080, "1080": 1080, " 720p ": 720,
		"1920x1080": 1080, "1280X720": 720,
	}
	for in, want := range good {
		got, err := ParseQuality(in)
		if err != nil || got != want {
			t.Errorf("ParseQuality(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"hd", "720i", "-1", "0", "1920x", "x", "99999"} {
		if _, err := ParseQuality(in); err == nil {
			t.Errorf("ParseQuality(%q) should fail", in)
		} else if !strings.Contains(err.Error(), in) {
			t.Errorf("error for %q should quote what was typed: %v", in, err)
		}
	}
}

func v(res string, bw uint32) *m3u8.Variant {
	return &m3u8.Variant{URI: res, VariantParams: m3u8.VariantParams{Resolution: res, Bandwidth: bw}}
}

func TestSelectBestVariant(t *testing.T) {
	ladder := []*m3u8.Variant{
		v("640x360", 800_000),
		v("1280x720", 2_500_000),
		v("1920x1080", 5_000_000),
		v("854x480", 1_200_000),
	}
	tests := []struct {
		name      string
		variants  []*m3u8.Variant
		maxHeight int
		want      string
	}{
		{"best by default", ladder, 0, "1920x1080"},
		{"exact height", ladder, 720, "1280x720"},
		{"requested above max gives max", ladder, 2160, "1920x1080"},
		{"between rungs rounds down", ladder, 900, "1280x720"},
		{"below all gives smallest", ladder, 240, "640x360"},
		{
			"same height prefers higher bitrate",
			[]*m3u8.Variant{v("1280x720", 1_000_000), v("1280x720", 3_000_000), v("1920x1080", 6_000_000)},
			720, "1280x720@3000000",
		},
		{
			"unknown resolution only as last resort",
			[]*m3u8.Variant{{URI: "nores", VariantParams: m3u8.VariantParams{Bandwidth: 9_000_000}}, v("1280x720", 2_000_000)},
			1080, "1280x720",
		},
		{
			"only unknown resolution",
			[]*m3u8.Variant{nil, {URI: "nores", VariantParams: m3u8.VariantParams{Bandwidth: 1}}},
			720, "nores",
		},
		{"empty", nil, 720, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := selectBestVariant(tt.variants, tt.maxHeight)
			var desc string
			if got != nil {
				desc = got.URI
				if strings.Contains(tt.want, "@") {
					desc = got.Resolution + "@" + strconv.FormatUint(uint64(got.Bandwidth), 10)
				}
			}
			if desc != tt.want {
				t.Errorf("got %q, want %q", desc, tt.want)
			}
		})
	}
}

func TestResolutionsFromVariants(t *testing.T) {
	got := resolutionsFromVariants([]*m3u8.Variant{
		v("1280x720", 2_000_000),
		v("1920x1080", 5_000_000),
		nil,
		v("1280x720", 3_000_000), // duplicate, higher bitrate kept
		{VariantParams: m3u8.VariantParams{Bandwidth: 1}}, // no resolution, skipped
		v("640x360", 800_000),
	})
	var names []string
	for _, r := range got {
		names = append(names, r.Name+"="+r.Resolution)
	}
	if want := "1080p=1920x1080,720p=1280x720,360p=640x360"; strings.Join(names, ",") != want {
		t.Errorf("got %v, want %s", names, want)
	}
	if got[1].Bandwidth != 3_000_000 {
		t.Errorf("duplicate kept bitrate %d, want the higher one", got[1].Bandwidth)
	}
}

func TestSafeFilename(t *testing.T) {
	tests := map[string]string{
		"Introduction":                 "Introduction",
		"Part 1: Basics / Setup":       "Part 1- Basics - Setup",
		`What is "Design"? <Really>|*`: "What is Design Really",
		"Tabs\tand\nnew\r\nlines":      "Tabs and new lines",
		"  lots   of   space  ":        "lots of space",
		"Bell\x07 and \x00null":        "Bell and null",
		"\ufeffBOM title":              "BOM title",
		"Ends with dots...":            "Ends with dots",
		"...hidden":                    "hidden",
		"CON":                          "_CON",
		"con.zip":                      "_con.zip",
		"Lpt1":                         "_Lpt1",
		"COM10":                        "COM10",
		"Console":                      "Console",
		"":                             "untitled",
		"???":                          "untitled",
		"...":                          "untitled",
		"Café — résumé 日本語":            "Café — résumé 日本語",
		"bad \xff\xfe utf8":            "bad utf8",
	}
	for in, want := range tests {
		if got := SafeFilename(in); got != want {
			t.Errorf("SafeFilename(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSafeFilenameTruncatesOnCharacterBoundary(t *testing.T) {
	// 3-byte characters: a byte cut at 200 would land mid-character.
	long := strings.Repeat("日", 100) // 300 bytes
	got := SafeFilename(long)
	if !utf8.ValidString(got) {
		t.Fatalf("result is not valid UTF-8: %q", got)
	}
	if len(got) > maxFilenameBytes {
		t.Errorf("len = %d, want <= %d", len(got), maxFilenameBytes)
	}
	if len(got) < maxFilenameBytes-3 {
		t.Errorf("cut too much: len = %d", len(got))
	}

	// A cut that leaves a trailing dot or space must still be cleaned.
	got = SafeFilename(strings.Repeat("a", 198) + " .b")
	if strings.HasSuffix(got, " ") || strings.HasSuffix(got, ".") {
		t.Errorf("trailing space or dot after truncation: %q", got[len(got)-5:])
	}
}
