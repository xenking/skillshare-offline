package skillshare

import "testing"

func TestParseCookiesFromFile(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{
			name: "netscape file with header comments",
			content: "# Netscape HTTP Cookie File\n" +
				"# https://curl.haxx.se/rfc/cookie_spec.html\n" +
				"# This is a generated file! Do not edit.\n\n" +
				".skillshare.com\tTRUE\t/\tTRUE\t1999999999\tfoo\tbar\n",
			want: "foo=bar",
		},
		{
			name: "httponly cookies are kept",
			content: "# Netscape HTTP Cookie File\n" +
				".skillshare.com\tTRUE\t/\tTRUE\t0\tvisitor\tabc\n" +
				"#HttpOnly_.skillshare.com\tTRUE\t/\tTRUE\t0\tsession\tsecret\n" +
				"#HttpOnly_www.skillshare.com\tFALSE\t/\tTRUE\t0\tcsrf\txyz\n",
			want: "visitor=abc; session=secret; csrf=xyz",
		},
		{
			name:    "only httponly cookie lines, no header",
			content: "#HttpOnly_.skillshare.com\tTRUE\t/\tTRUE\t0\tsession\tsecret\n",
			want:    "session=secret",
		},
		{
			name: "cookies for other sites are dropped",
			content: "# Netscape HTTP Cookie File\n" +
				".google.com\tTRUE\t/\tTRUE\t0\tNID\tgoogle\n" +
				".notskillshare.com\tTRUE\t/\tTRUE\t0\tevil\t1\n" +
				"skillshare.com.evil.net\tTRUE\t/\tTRUE\t0\tevil2\t1\n" +
				".skillshare.com\tTRUE\t/\tTRUE\t0\tkeep\tme\n",
			want: "keep=me",
		},
		{
			name:    "windows line endings",
			content: "# Netscape HTTP Cookie File\r\n.skillshare.com\tTRUE\t/\tTRUE\t0\ta\t1\r\n.skillshare.com\tTRUE\t/\tTRUE\t0\tb\t2\r\n",
			want:    "a=1; b=2",
		},
		{
			name:    "netscape without header comments",
			content: ".skillshare.com\tTRUE\t/\tTRUE\t0\ta\t1\n",
			want:    "a=1",
		},
		{
			name:    "value containing equals sign",
			content: "# Netscape HTTP Cookie File\n.skillshare.com\tTRUE\t/\tTRUE\t0\ttok\tab==\n",
			want:    "tok=ab==",
		},
		{
			name:    "raw cookie header",
			content: "foo=bar; session=secret",
			want:    "foo=bar; session=secret",
		},
		{
			name:    "raw cookie header with attributes",
			content: "foo=bar; Path=/; Domain=.skillshare.com; Secure; HttpOnly; session=secret",
			want:    "foo=bar; session=secret",
		},
		{
			name:    "empty",
			content: "   \n",
			want:    "",
		},
		{
			name:    "only comments",
			content: "# Netscape HTTP Cookie File\n# nothing here\n",
			want:    "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ParseCookiesFromFile(tt.content); got != tt.want {
				t.Errorf("ParseCookiesFromFile() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestIsSkillshareDomain(t *testing.T) {
	for domain, want := range map[string]bool{
		"skillshare.com":          true,
		".skillshare.com":         true,
		"www.skillshare.com":      true,
		"API.Skillshare.com":      true,
		"notskillshare.com":       false,
		"skillshare.com.evil.net": false,
		"":                        false,
	} {
		if got := isSkillshareDomain(domain); got != want {
			t.Errorf("isSkillshareDomain(%q) = %v, want %v", domain, got, want)
		}
	}
}
