package skillshare

import (
	"errors"
	"net/http"
	"net/url"
)

// IsSkillshareURL reports whether raw is an https URL on skillshare.com or
// one of its subdomains. Session cookies are only ever sent to such URLs.
func IsSkillshareURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return isCookieSafeURL(u)
}

func isCookieSafeURL(u *url.URL) bool {
	return u != nil && u.Scheme == "https" && u.User == nil && isSkillshareDomain(u.Hostname())
}

// SetCookieIfSafe adds the Cookie header to req only if req goes to Skillshare
// over https.
func SetCookieIfSafe(req *http.Request, cookies string) {
	req.Header.Del("Cookie")
	if cookies != "" && isCookieSafeURL(req.URL) {
		req.Header.Set("Cookie", cookies)
	}
}

// CheckRedirect is an http.Client CheckRedirect func that drops the Cookie
// header whenever a redirect leads away from https Skillshare URLs, for
// example to a file storage host or to plain http.
func CheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if !isCookieSafeURL(req.URL) {
		req.Header.Del("Cookie")
	}
	return nil
}
