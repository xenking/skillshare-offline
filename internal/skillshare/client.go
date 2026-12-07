package skillshare

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Client handles communication with the Skillshare API
type Client struct {
	httpClient *http.Client
	cookies    string
}

// ClientOption configures a Client.
type ClientOption func(*Client)

// WithTransport makes the client send requests through rt. Tests use it to
// reach a local server. Timeouts and the cookie-safe redirect rule still
// apply.
func WithTransport(rt http.RoundTripper) ClientOption {
	return func(c *Client) { c.httpClient.Transport = rt }
}

// NewClient creates a new Skillshare API client
func NewClient(cookies string, opts ...ClientOption) *Client {
	c := &Client{
		// API responses are small JSON documents, so a total timeout is safe.
		httpClient: &http.Client{Timeout: 60 * time.Second, CheckRedirect: CheckRedirect},
		cookies:    cookies,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// ParseCourseURL extracts the class ID from a Skillshare course URL
func ParseCourseURL(url string) (int, error) {
	// Match URLs like:
	// https://www.skillshare.com/en/classes/class-name/1234567
	// https://www.skillshare.com/classes/class-name/1234567
	re := regexp.MustCompile(`skillshare\.com/(?:en/)?classes/[^/]+/(\d+)`)
	matches := re.FindStringSubmatch(url)
	if len(matches) < 2 {
		return 0, fmt.Errorf("could not extract class ID from URL: %s", url)
	}

	id, err := strconv.Atoi(matches[1])
	if err != nil {
		return 0, fmt.Errorf("invalid class ID: %s", matches[1])
	}

	return id, nil
}

// FetchClassData retrieves class/course data from the Skillshare API
func (c *Client) FetchClassData(ctx context.Context, classID int) (*ClassData, error) {
	url := fmt.Sprintf("https://api.skillshare.com/classes/%d", classID)

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}

	req.Header = http.Header{
		"Accept":     {"application/vnd.skillshare.class+json;,version=0.8"},
		"User-Agent": {"Skillshare/5.3.0; Android 9.0.1"},
		"Host":       {"api.skillshare.com"},
		"Referer":    {"https://www.skillshare.com/"},
	}
	SetCookieIfSafe(req, c.cookies)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("class not found (ID: %d)", classID)
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("authentication failed - check your cookies")
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("API error: status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var classData ClassData
	if err := json.Unmarshal(body, &classData); err != nil {
		return nil, fmt.Errorf("failed to parse API response: %w", err)
	}

	return &classData, nil
}

// FetchClassResources retrieves downloadable resources/attachments for a class
func (c *Client) FetchClassResources(ctx context.Context, classID int) (*ClassResources, error) {
	url := fmt.Sprintf("https://api.skillshare.com/classes/%d/attachments", classID)

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}

	req.Header = http.Header{
		"Accept":     {"application/json"},
		"User-Agent": {"Skillshare/5.3.0; Android 9.0.1"},
		"Host":       {"api.skillshare.com"},
		"Referer":    {"https://www.skillshare.com/"},
	}
	SetCookieIfSafe(req, c.cookies)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to fetch resources: status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var resources ClassResources
	if err := json.Unmarshal(body, &resources); err != nil {
		return nil, fmt.Errorf("failed to parse resources response: %w", err)
	}

	return &resources, nil
}

// FetchProjects retrieves student projects for a class
func (c *Client) FetchProjects(ctx context.Context, classSlug string, classSKU int) (*ProjectsResponse, error) {
	url := fmt.Sprintf("https://www.skillshare.com/en/classes/%s/%d/projects?format=json", classSlug, classSKU)

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}

	req.Header = http.Header{
		"Accept":           {"application/json, text/javascript, */*; q=0.01"},
		"User-Agent":       {"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36"},
		"Referer":          {fmt.Sprintf("https://www.skillshare.com/en/classes/%s/%d/projects", classSlug, classSKU)},
		"X-Requested-With": {"XMLHttpRequest"},
	}
	SetCookieIfSafe(req, c.cookies)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to fetch projects: status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var projects ProjectsResponse
	if err := json.Unmarshal(body, &projects); err != nil {
		return nil, fmt.Errorf("failed to parse projects response: %w", err)
	}

	return &projects, nil
}

// ExtractCloudflareUID extracts the Cloudflare Stream video UID from the stream link
func ExtractCloudflareUID(streamHref string) string {
	// Stream href looks like: https://api.skillshare.com/sessions/{id}/stream
	// We need to call this endpoint to get the actual Cloudflare stream URL
	// For now, we'll extract from the video_hashed_id which contains the CF UID
	return streamHref
}

// GetVideoStreamURL fetches the actual video stream URL from the session stream endpoint
func (c *Client) GetVideoStreamURL(ctx context.Context, streamHref string) (string, error) {
	if streamHref == "" {
		return "", fmt.Errorf("no stream URL available")
	}

	// Handle relative URLs by prepending the API base
	if strings.HasPrefix(streamHref, "/") {
		streamHref = "https://api.skillshare.com" + streamHref
	}

	req, err := http.NewRequestWithContext(ctx, "GET", streamHref, nil)
	if err != nil {
		return "", err
	}

	req.Header = http.Header{
		"Accept":     {"application/json"},
		"User-Agent": {"Skillshare/5.3.0; Android 9.0.1"},
		"Host":       {"api.skillshare.com"},
		"Referer":    {"https://www.skillshare.com/"},
	}
	SetCookieIfSafe(req, c.cookies)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("failed to get stream URL: status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	streamURL, err := extractStreamURL(body)
	if err != nil {
		// Don't print the response itself: it can contain account details or
		// signed links.
		return "", fmt.Errorf("%w (%d bytes, content type %q)", err, len(body), resp.Header.Get("Content-Type"))
	}
	return streamURL, nil
}

var (
	// cloudflareManifestRe matches a Cloudflare Stream HLS manifest URL and
	// captures the video UID.
	cloudflareManifestRe = regexp.MustCompile(`https://(?:customer-[a-z0-9]+\.cloudflarestream\.com|videodelivery\.net)/([a-f0-9]{32})/manifest/video\.m3u8[^"'\s<>\\]*`)
	// hlsManifestRe matches any https HLS manifest URL.
	hlsManifestRe = regexp.MustCompile(`https://[^"'\s<>\\]+\.m3u8[^"'\s<>\\]*`)
)

// errNoStreamURL is returned when a stream response has no usable video link.
var errNoStreamURL = errors.New("could not find video URL in stream response")

// extractStreamURL finds the HLS manifest URL in a stream endpoint response.
//
// It looks, in order, at known JSON fields, then for Cloudflare Stream
// manifest links, then for any HLS manifest link. It never guesses: if the
// response mentions more than one different video, it returns an error
// rather than risk downloading the wrong lesson.
func extractStreamURL(body []byte) (string, error) {
	var streamResp struct {
		URL      string `json:"url"`
		VideoURL string `json:"video_url"`
		HLS      string `json:"hls"`
		Stream   string `json:"stream"`
		Source   string `json:"source"`
	}
	if err := json.Unmarshal(body, &streamResp); err == nil {
		for _, u := range []string{streamResp.URL, streamResp.VideoURL, streamResp.HLS, streamResp.Stream, streamResp.Source} {
			if isManifestURL(u) {
				return u, nil
			}
		}
	}

	// Links inside JSON strings are often escaped (https:\/\/...).
	text := strings.NewReplacer(`\/`, `/`, `\u0026`, `&`).Replace(string(body))

	// Cloudflare Stream manifests: all links must be for the same video.
	if matches := cloudflareManifestRe.FindAllStringSubmatch(text, -1); len(matches) > 0 {
		uid := matches[0][1]
		for _, m := range matches[1:] {
			if m[1] != uid {
				return "", fmt.Errorf("stream response mentions more than one video (%s, %s); not guessing which to download", uid, m[1])
			}
		}
		return matches[0][0], nil
	}

	// Any other HLS manifest, only if there is exactly one.
	if found := uniqueStrings(hlsManifestRe.FindAllString(text, -1)); len(found) == 1 {
		return found[0], nil
	} else if len(found) > 1 {
		return "", fmt.Errorf("stream response has %d different video links; not guessing which to download", len(found))
	}

	return "", errNoStreamURL
}

// isManifestURL reports whether s is an https link to an HLS manifest.
func isManifestURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && strings.HasSuffix(u.Path, ".m3u8")
}

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// ParseCookiesFromFile reads cookies from a cookies file and returns a Cookie
// header value.
// Supports:
//   - Netscape format (cookies.txt): domain\tflag\tpath\tsecure\texpiration\tname\tvalue,
//     usually preceded by "# Netscape HTTP Cookie File" comment lines. Only
//     cookies for skillshare.com are kept.
//   - Raw cookie format: name=value; name2=value2 (possibly with attributes)
func ParseCookiesFromFile(content string) string {
	content = strings.TrimSpace(content)
	if content == "" {
		return ""
	}

	lines := strings.Split(content, "\n")
	if isNetscapeFormat(lines) {
		return parseNetscapeCookies(lines)
	}

	return parseRawCookies(content)
}

// httpOnlyPrefix marks HttpOnly cookies in Netscape cookie files. Lines with
// it are cookies, not comments.
const httpOnlyPrefix = "#HttpOnly_"

// isNetscapeFormat reports whether the file looks like a Netscape cookies.txt:
// it has the standard header, or any cookie line with tab-separated fields.
func isNetscapeFormat(lines []string) bool {
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "# Netscape HTTP Cookie File") || strings.HasPrefix(line, "# HTTP Cookie File") {
			return true
		}
		if strings.HasPrefix(line, "#") && !strings.HasPrefix(line, httpOnlyPrefix) {
			continue
		}
		if strings.Count(line, "\t") >= 6 {
			return true
		}
	}
	return false
}

// parseNetscapeCookies parses Netscape cookie format, keeping only cookies
// whose domain is skillshare.com or one of its subdomains.
func parseNetscapeCookies(lines []string) string {
	var cookies []string

	for _, line := range lines {
		line = strings.TrimRight(line, "\r\n")
		if strings.TrimSpace(line) == "" {
			continue
		}

		if strings.HasPrefix(line, httpOnlyPrefix) {
			line = strings.TrimPrefix(line, httpOnlyPrefix)
		} else if strings.HasPrefix(line, "#") {
			continue
		}

		// Netscape cookie format: domain, flag, path, secure, expiration, name, value
		fields := strings.Split(line, "\t")
		if len(fields) < 7 {
			continue
		}

		if !isSkillshareDomain(fields[0]) {
			continue
		}

		name := strings.TrimSpace(fields[5])
		value := strings.TrimSpace(fields[6])
		if name == "" {
			continue
		}
		cookies = append(cookies, fmt.Sprintf("%s=%s", name, value))
	}

	return strings.Join(cookies, "; ")
}

// isSkillshareDomain reports whether a cookie domain belongs to skillshare.com.
func isSkillshareDomain(domain string) bool {
	domain = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(domain), "."))
	return domain == "skillshare.com" || strings.HasSuffix(domain, ".skillshare.com")
}

// parseRawCookies parses raw cookie format (name=value; name2=value2)
func parseRawCookies(content string) string {
	// The content might be a single line with cookie data including attributes
	// We need to extract just the name=value pairs, excluding attributes
	// like expires, Max-Age, path, domain, secure, HttpOnly, SameSite

	var cookies []string
	knownAttributes := map[string]bool{
		"expires":  true,
		"max-age":  true,
		"path":     true,
		"domain":   true,
		"secure":   true,
		"httponly": true,
		"samesite": true,
	}

	// Split by semicolon
	parts := strings.Split(content, ";")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}

		// Check if it's an attribute (no = or known attribute name)
		if !strings.Contains(part, "=") {
			continue
		}

		// Split by first =
		idx := strings.Index(part, "=")
		if idx == -1 {
			continue
		}

		name := strings.TrimSpace(part[:idx])
		nameLower := strings.ToLower(name)

		// Skip known attributes
		if knownAttributes[nameLower] {
			continue
		}

		// This is a cookie
		cookies = append(cookies, part)
	}

	return strings.Join(cookies, "; ")
}

// FetchProjectGuide retrieves the project guide (instructions + attachments) from the web endpoint
func (c *Client) FetchProjectGuide(ctx context.Context, webURL string) (*ProjectGuideResponse, error) {
	// Ensure URL is clean of query params
	baseURL := strings.Split(webURL, "?")[0]
	url := fmt.Sprintf("%s/projects?format=json", baseURL)

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}

	req.Header = http.Header{
		"Accept":     {"application/json"},
		"User-Agent": {"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"},
		"Referer":    {baseURL},
	}
	SetCookieIfSafe(req, c.cookies)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d fetching project guide", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var guide ProjectGuideResponse
	if err := json.Unmarshal(body, &guide); err != nil {
		return nil, fmt.Errorf("failed to parse project guide: %w", err)
	}

	return &guide, nil
}
