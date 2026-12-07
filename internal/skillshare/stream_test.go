package skillshare

import (
	"errors"
	"strings"
	"testing"
)

const (
	uidA = "0123456789abcdef0123456789abcdef"
	uidB = "fedcba9876543210fedcba9876543210"
)

func TestExtractStreamURL(t *testing.T) {
	cfA := "https://customer-abc123.cloudflarestream.com/" + uidA + "/manifest/video.m3u8"

	tests := []struct {
		name    string
		body    string
		want    string
		wantErr string
	}{
		{
			name: "json url field",
			body: `{"url":"` + cfA + `"}`,
			want: cfA,
		},
		{
			name: "json hls field with query",
			body: `{"hls":"https://videodelivery.net/` + uidA + `/manifest/video.m3u8?clientBandwidthHint=10"}`,
			want: "https://videodelivery.net/" + uidA + "/manifest/video.m3u8?clientBandwidthHint=10",
		},
		{
			name: "json field that isn't a manifest is ignored",
			body: `{"url":"https://www.skillshare.com/en/classes/x/1","data":{"src":"` + cfA + `"}}`,
			want: cfA,
		},
		{
			name: "escaped link inside json",
			body: `{"player":{"src":"https:\/\/videodelivery.net\/` + uidA + `\/manifest\/video.m3u8"}}`,
			want: "https://videodelivery.net/" + uidA + "/manifest/video.m3u8",
		},
		{
			name: "same video linked twice is fine",
			body: `<video src="` + cfA + `"></video><a href="` + cfA + `">x</a>`,
			want: cfA,
		},
		{
			name:    "two different videos is refused",
			body:    `{"a":"` + cfA + `","b":"https://videodelivery.net/` + uidB + `/manifest/video.m3u8"}`,
			wantErr: "more than one video",
		},
		{
			name: "single other hls manifest",
			body: `{"player":"https://cdn.example.net/v/1/index.m3u8"}`,
			want: "https://cdn.example.net/v/1/index.m3u8",
		},
		{
			name:    "several other hls manifests are refused",
			body:    `{"a":"https://cdn.example.net/1.m3u8","b":"https://cdn.example.net/2.m3u8"}`,
			wantErr: "different video links",
		},
		{
			// The old code turned any 32-character hex string (here a
			// session or user ID) into a video link.
			name:    "bare hex id is not guessed",
			body:    `{"session_id":"` + uidA + `","user_hash":"` + uidB + `"}`,
			wantErr: errNoStreamURL.Error(),
		},
		{
			name:    "plain http manifest is not accepted from json",
			body:    `{"url":"http://videodelivery.net/` + uidA + `/manifest/video.m3u8"}`,
			wantErr: errNoStreamURL.Error(),
		},
		{
			name:    "empty",
			body:    ``,
			wantErr: errNoStreamURL.Error(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := extractStreamURL([]byte(tt.body))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want containing %q (got URL %q)", err, tt.wantErr, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestExtractStreamURLNoGuessErrorIsSentinel(t *testing.T) {
	_, err := extractStreamURL([]byte(`{"id":"` + uidA + `"}`))
	if !errors.Is(err, errNoStreamURL) {
		t.Errorf("err = %v, want errNoStreamURL", err)
	}
}
