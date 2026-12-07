package redact

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestString(t *testing.T) {
	tests := map[string]string{
		`Get "https://cdn.example.com/file.zip?X-Amz-Signature=abc&token=xyz": EOF`: `Get "https://cdn.example.com/file.zip?REDACTED": EOF`,
		"HTTP 403 downloading https://videodelivery.net/uid/seg_1.m4s?sig=secret":   "HTTP 403 downloading https://videodelivery.net/uid/seg_1.m4s?REDACTED",
		"see https://www.skillshare.com/en/classes/x/1#frag":                        "see https://www.skillshare.com/en/classes/x/1?REDACTED",
		"two: http://a.test/p?x=1 and https://b.test/q?y=2":                         "two: http://a.test/p?REDACTED and https://b.test/q?REDACTED",
		"no query: https://www.skillshare.com/en/classes/x/1":                       "no query: https://www.skillshare.com/en/classes/x/1",
		"no url at all": "no url at all",
	}
	for in, want := range tests {
		if got := String(in); got != want {
			t.Errorf("String(%q)\n got  %q\n want %q", in, got, want)
		}
	}
}

func TestErrorKeepsWrapping(t *testing.T) {
	base := fmt.Errorf("Get \"https://x.test/a?token=secret\": %w", context.Canceled)
	err := Error(base)
	if strings.Contains(err.Error(), "secret") {
		t.Errorf("token not removed: %q", err)
	}
	if !errors.Is(err, context.Canceled) {
		t.Error("errors.Is no longer finds the wrapped error")
	}
	if Error(nil) != nil {
		t.Error("Error(nil) should be nil")
	}
	plain := errors.New("plain")
	if Error(plain) != plain {
		t.Error("an error with nothing to redact should be returned unchanged")
	}
}
