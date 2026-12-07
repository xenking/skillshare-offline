package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cristalhq/acmd"
	"github.com/xenking/skillshare-offline/internal/cloudflare"
	"github.com/xenking/skillshare-offline/internal/fsutil"
	"github.com/xenking/skillshare-offline/internal/redact"
	"github.com/xenking/skillshare-offline/internal/skillshare"
)

// resourceIdleTimeout aborts a resource download when no data arrives for
// this long. There is no limit on total time, so large files still work.
var resourceIdleTimeout = 60 * time.Second

// resourceHTTPClient downloads class resources. It times out stuck
// connections and slow responses; stalled bodies are handled by
// resourceIdleTimeout.
var resourceHTTPClient = newResourceHTTPClient(&http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	DialContext:           (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	TLSHandshakeTimeout:   15 * time.Second,
	ResponseHeaderTimeout: 60 * time.Second,
	IdleConnTimeout:       90 * time.Second,
	ForceAttemptHTTP2:     true,
})

// newResourceHTTPClient returns a client that never forwards the Skillshare
// session cookies when a download redirects to another host.
func newResourceHTTPClient(transport http.RoundTripper) *http.Client {
	return &http.Client{Transport: transport, CheckRedirect: skillshare.CheckRedirect}
}

type Config struct {
	CourseURL     string
	CookieFile    string
	OutputDir     string
	Quality       string
	Verbose       bool
	SkipVideos    bool
	SkipResources bool
	ListQualities bool

	ParallelVideos   int
	ParallelSegments int
}

const (
	defaultParallelVideos = 2
	maxParallelVideos     = 8
	maxParallelSegments   = 16
)

// validate checks option values before any network work starts.
func (c *Config) validate() error {
	if c.CourseURL == "" {
		return fmt.Errorf("course URL is required (use --url)")
	}
	if c.SkipVideos && c.SkipResources && !c.ListQualities {
		return fmt.Errorf("--skip-videos and --skip-resources together leave nothing to download")
	}
	if c.ParallelVideos < 1 || c.ParallelVideos > maxParallelVideos {
		return fmt.Errorf("--parallel-videos must be between 1 and %d", maxParallelVideos)
	}
	if c.ParallelSegments < 1 || c.ParallelSegments > maxParallelSegments {
		return fmt.Errorf("--parallel-segments must be between 1 and %d", maxParallelSegments)
	}
	if _, err := cloudflare.ParseQuality(c.Quality); err != nil {
		return err
	}
	return nil
}

var verbose bool

// version is set at build time with -ldflags "-X main.version=..."
// (see Makefile); plain `go build` and `go install` report "dev".
var version = "dev"

func (c *Config) Flags() *flag.FlagSet {
	fs := flag.NewFlagSet("download", flag.ContinueOnError)
	fs.StringVar(&c.CourseURL, "url", "", "Skillshare course URL")
	fs.StringVar(&c.CourseURL, "c", "", "Skillshare course URL (shorthand)")
	fs.StringVar(&c.CookieFile, "cookie-file", "cookies.txt", "Path to cookies.txt file")
	fs.StringVar(&c.OutputDir, "output-dir", "./downloaded", "Output directory")
	fs.StringVar(&c.OutputDir, "o", "./downloaded", "Output directory (shorthand)")
	fs.StringVar(&c.Quality, "quality", "", "Highest quality to download, e.g. 720p, 1080 or 1920x1080 (default: best available)")
	fs.StringVar(&c.Quality, "q", "", "Highest quality to download (shorthand)")
	fs.BoolVar(&c.ListQualities, "list-qualities", false, "List the video qualities this class offers, then exit")
	fs.IntVar(&c.ParallelVideos, "parallel-videos", defaultParallelVideos, fmt.Sprintf("How many videos to download at once (1-%d)", maxParallelVideos))
	fs.IntVar(&c.ParallelSegments, "parallel-segments", cloudflare.DefaultSegmentConcurrency, fmt.Sprintf("How many pieces of each video to download at once (1-%d)", maxParallelSegments))
	fs.BoolVar(&c.Verbose, "verbose", false, "enable verbose output")
	fs.BoolVar(&c.Verbose, "v", false, "enable verbose output (shorthand)")
	fs.BoolVar(&c.SkipVideos, "skip-videos", false, "Skip video downloads")
	fs.BoolVar(&c.SkipResources, "skip-resources", false, "Skip resource/attachment downloads")
	return fs
}

func main() {
	log.SetFlags(0)
	log.SetPrefix("skillshare-dl: ")

	cmds := []acmd.Command{
		{
			Name:        "download",
			Alias:       "dl",
			Description: "Download a skillshare class",
			ExecFunc: func(ctx context.Context, args []string) error {
				var cfg Config
				if err := cfg.Flags().Parse(args); err != nil {
					return err
				}

				if err := cfg.validate(); err != nil {
					return err
				}

				verbose = cfg.Verbose
				return runDownload(ctx, cfg)
			},
		},
	}

	r := acmd.RunnerOf(cmds, acmd.Config{
		AppName:        "skillshare-dl",
		AppDescription: "Skillshare Offline Downloader",
		Version:        version,
	})

	if err := r.Run(); err != nil {
		log.Printf("Error: %v", redact.Error(err))
		os.Exit(1)
	}
}

func runDownload(ctx context.Context, cfg Config) error {
	printInfo(fmt.Sprintf("Starting download for %s", redact.String(cfg.CourseURL)))

	if ctx.Err() != nil {
		return ctx.Err()
	}

	// Parse course URL
	classID, err := skillshare.ParseCourseURL(cfg.CourseURL)
	if err != nil {
		return fmt.Errorf("invalid course URL: %w", err)
	}
	printInfo(fmt.Sprintf("Class ID: %d", classID))

	maxHeight, err := cloudflare.ParseQuality(cfg.Quality)
	if err != nil {
		return err
	}

	// Fail before downloading anything if ffmpeg is missing.
	if !cfg.SkipVideos && !cfg.ListQualities {
		if err := cloudflare.CheckFFmpeg(); err != nil {
			return err
		}
	}

	// Load cookies
	cookieData, err := os.ReadFile(cfg.CookieFile)
	if err != nil {
		return fmt.Errorf("failed to read cookie file: %w", err)
	}
	cookies := skillshare.ParseCookiesFromFile(string(cookieData))
	if cookies == "" {
		return fmt.Errorf("no cookies found in %s", cfg.CookieFile)
	}
	printInfo("Cookies loaded")

	// Create Skillshare client
	client := skillshare.NewClient(cookies)

	// Fetch class data
	printInfo("Fetching course data...")
	classData, err := client.FetchClassData(ctx, classID)
	if err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("operation cancelled")
		}
		return fmt.Errorf("failed to fetch class data: %w", err)
	}

	printInfo(fmt.Sprintf("Course: %s by %s", classData.Title, classData.Embedded.Teacher.FullName))
	printInfo(fmt.Sprintf("Videos: %d | Duration: %s", classData.NumVideos, classData.TotalVideosDuration))

	if cfg.ListQualities {
		downloader := cloudflare.NewDownloader(cloudflare.Options{})
		defer downloader.Close()
		return listQualities(ctx, os.Stdout, client, downloader, classData.ToLessons())
	}

	// Output directory
	safeName := cloudflare.SafeFilename(classData.Title)
	classDirName := fmt.Sprintf("[%d] %s", classID, safeName)
	classDir := filepath.Join(cfg.OutputDir, classDirName)

	if err := os.MkdirAll(classDir, 0o755); err != nil {
		return fmt.Errorf("failed to create course directory: %w", err)
	}
	printInfo(fmt.Sprintf("Output Dir: %s", classDir))

	// Download resources
	var resourceFailures int
	if !cfg.SkipResources {
		resourceDir := filepath.Join(classDir, "resources")
		os.MkdirAll(resourceDir, 0o755)

		targetURL := classData.WebURL
		if targetURL == "" {
			targetURL = cfg.CourseURL
		}

		printInfo("Fetching resources...")
		resourceFailures = downloadResources(ctx, client, targetURL, resourceDir, cookies)

		if empty, _ := os.ReadDir(resourceDir); len(empty) == 0 {
			os.Remove(resourceDir)
		}
	}

	if cfg.SkipVideos {
		printInfo("Skipping video downloads as requested")
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return summaryError(0, 0, resourceFailures)
	}

	// Create cloudflare downloader
	downloader := cloudflare.NewDownloader(cloudflare.Options{SegmentConcurrency: cfg.ParallelSegments})
	defer downloader.Close()

	lessons := classData.ToLessons()
	totalLessons := len(lessons)

	// Reuse videos saved under a different lesson number by an earlier run.
	wanted := make([]string, len(lessons))
	for i, lesson := range lessons {
		wanted[i] = videoFilename(i+1, cloudflare.SafeFilename(lesson.Title))
	}
	renamed, err := reuseRenumberedVideos(classDir, wanted)
	for _, r := range renamed {
		printInfo("Renumbered: " + r)
	}
	if err != nil {
		log.Printf("WARN: Could not renumber existing videos: %v", err)
	}

	printInfo(fmt.Sprintf("Downloading %d videos...", totalLessons))

	var successCount int32
	var failCount int32
	var wg sync.WaitGroup
	sem := make(chan struct{}, cfg.ParallelVideos)

	for i, lesson := range lessons {
		if ctx.Err() != nil {
			break // cancelled: start nothing new, but wait for running downloads below
		}

		wg.Add(1)
		go func(i int, lesson skillshare.Lesson) {
			defer wg.Done()

			select {
			case sem <- struct{}{}: // Acquire
			case <-ctx.Done():
				return // Context cancelled
			}
			defer func() { <-sem }() // Release

			if ctx.Err() != nil {
				return
			}

			if verbose {
				log.Printf("[%d/%d] Starting: %s", i+1, totalLessons, lesson.Title)
			}

			if lesson.StreamURL == "" {
				log.Printf("WARN: [%d] No stream URL available", i+1)
				atomic.AddInt32(&failCount, 1)
				return
			}

			videoURL, err := client.GetVideoStreamURL(ctx, lesson.StreamURL)
			if err != nil {
				log.Printf("WARN: [%d] Failed to get video URL: %v", i+1, redact.Error(err))
				atomic.AddInt32(&failCount, 1)
				return
			}

			outputFile := filepath.Join(classDir, wanted[i])

			if _, err := os.Stat(outputFile); err == nil {
				if verbose {
					log.Printf("[%d/%d] Exists: %s", i+1, totalLessons, lesson.Title)
				}
				atomic.AddInt32(&successCount, 1)
				return
			}

			printInfo(fmt.Sprintf("Downloading [%d/%d]: %s", i+1, totalLessons, lesson.Title))
			resolution, err := downloader.DownloadVideo(ctx, videoURL, outputFile, maxHeight)
			if err != nil {
				if ctx.Err() == nil {
					log.Printf("ERROR: [%d] Download failed: %v", i+1, redact.Error(err))
				}
				atomic.AddInt32(&failCount, 1)
				return
			}

			if verbose {
				log.Printf("[%d/%d] Saved at %s: %s", i+1, totalLessons, resolution, lesson.Title)
			}
			atomic.AddInt32(&successCount, 1)
		}(i, lesson)
	}

	// Always wait, even when cancelled, so ffmpeg and partial files are
	// cleaned up before the program exits.
	wg.Wait()

	if ctx.Err() != nil {
		printInfo("Process interrupted. Exiting gracefully...")
		return ctx.Err()
	}

	printInfo("─────────────────────────────────────────")
	printInfo(fmt.Sprintf("Completed: %d/%d videos", successCount, totalLessons))
	if failCount > 0 {
		printInfo(fmt.Sprintf("Failed: %d videos", failCount))
	}
	if resourceFailures > 0 {
		printInfo(fmt.Sprintf("Failed: %d resources", resourceFailures))
	}

	return summaryError(int(failCount), totalLessons, resourceFailures)
}

// summaryError returns an error when anything failed, so the program exits
// with a non-zero status that scripts can detect.
func summaryError(failedVideos, totalVideos, failedResources int) error {
	var parts []string
	if failedVideos > 0 {
		parts = append(parts, fmt.Sprintf("%d of %d videos failed", failedVideos, totalVideos))
	}
	if failedResources > 0 {
		parts = append(parts, fmt.Sprintf("%d resources failed", failedResources))
	}
	if len(parts) == 0 {
		return nil
	}
	return fmt.Errorf("%s; run the same command again to retry", strings.Join(parts, ", "))
}

func printInfo(msg string) {
	log.Println(msg)
}

// downloadResources saves the project instructions and attachments and
// returns how many of them failed.
func downloadResources(ctx context.Context, client *skillshare.Client, webURL, resourceDir string, cookies string) int {
	guide, err := client.FetchProjectGuide(ctx, webURL)
	if err != nil {
		if ctx.Err() != nil {
			return 0
		}
		log.Printf("WARN: Fetching project guide failed: %v", redact.Error(err))
		return 1
	}

	attachments := guide.ProjectGuide.Attachments
	instructions := guide.ProjectGuide.ProjectGuideHTML

	if len(attachments) == 0 && instructions == "" {
		if verbose {
			log.Println("No resources available")
		}
		return 0
	}

	failures := 0

	if instructions != "" {
		instPath := filepath.Join(resourceDir, "Project_Instructions.html")
		htmlContent := fmt.Sprintf(`<!DOCTYPE html>
<html>
<head><meta charset="UTF-8"><title>Project Instructions</title>
<style>body { font-family: sans-serif; max-width: 800px; margin: 2em auto; padding: 0 1em; line-height: 1.6; } img { max-width: 100%%; }</style>
</head><body><h1>Project Instructions</h1>%s</body></html>`, instructions)

		if err := fsutil.CopyToFileAtomic(instPath, strings.NewReader(htmlContent)); err != nil {
			log.Printf("ERROR: Failed to save Project_Instructions.html: %v", err)
			failures++
		} else if verbose {
			log.Println("Saved Project_Instructions.html")
		}
	}

	for _, att := range attachments {
		if ctx.Err() != nil {
			return failures
		}

		if att.URL == "" {
			continue
		}
		filename := resourceFilename(att.Title, att.URL)

		outputPath := filepath.Join(resourceDir, filename)
		if _, err := os.Stat(outputPath); err == nil {
			continue
		}

		printInfo(fmt.Sprintf("Downloading Resource: %s (%s)", filename, att.Size))

		if err := downloadFile(ctx, att.URL, outputPath, cookies); err != nil {
			if ctx.Err() != nil {
				return failures
			}
			log.Printf("ERROR: Failed resource %s: %v", filename, redact.Error(err))
			failures++
		}
	}
	return failures
}

// downloadFile saves urlStr to outputPath. The file only appears at
// outputPath once it is complete; a failed or interrupted download leaves
// nothing behind, so the next run retries it.
func downloadFile(ctx context.Context, urlStr, outputPath, cookies string) error {
	reqCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, "GET", urlStr, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36")
	// Attachments are often stored on other hosts (e.g. cloud storage).
	// Only send the session cookies to Skillshare itself.
	skillshare.SetCookieIfSafe(req, cookies)

	resp, err := resourceHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	body := fsutil.NewIdleTimeoutReader(resp.Body, resourceIdleTimeout, cancel)
	defer body.Stop()

	if err := fsutil.CopyToFileAtomic(outputPath, body); err != nil {
		if ctx.Err() == nil && reqCtx.Err() != nil {
			return fmt.Errorf("download stalled: no data for %s", resourceIdleTimeout)
		}
		return err
	}
	return nil
}

// resourceFilename builds a safe file name for an attachment. If the title
// has no extension, the extension is taken from the URL's path (never from
// its query string) and kept only if it is short and plain.
func resourceFilename(title, rawURL string) string {
	name := cloudflare.SafeFilename(title)
	if filepath.Ext(name) != "" {
		return name
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return name
	}
	ext := strings.ToLower(path.Ext(u.Path))
	if len(ext) < 2 || len(ext) > 10 {
		return name
	}
	for _, r := range ext[1:] {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return name
		}
	}
	return name + ext
}

// listQualities prints the video qualities offered for the class, using
// the first lesson that has a video.
func listQualities(ctx context.Context, w io.Writer, client *skillshare.Client, downloader *cloudflare.Downloader, lessons []skillshare.Lesson) error {
	for _, lesson := range lessons {
		if lesson.StreamURL == "" {
			continue
		}
		videoURL, err := client.GetVideoStreamURL(ctx, lesson.StreamURL)
		if err != nil {
			return fmt.Errorf("failed to get video URL: %w", err)
		}
		resolutions, err := downloader.GetAvailableResolutions(ctx, videoURL)
		if err != nil {
			return fmt.Errorf("failed to read qualities: %w", err)
		}
		fmt.Fprint(w, formatQualities(lesson.Title, resolutions))
		return nil
	}
	return fmt.Errorf("no lesson with a video found")
}

func formatQualities(lessonTitle string, resolutions []cloudflare.Resolution) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Qualities available (from lesson %q):\n", lessonTitle)
	if len(resolutions) == 0 {
		b.WriteString("  none listed\n")
	}
	for _, r := range resolutions {
		fmt.Fprintf(&b, "  %-6s %-10s %6.1f Mbps\n", r.Name, r.Resolution, float64(r.Bandwidth)/1e6)
	}
	b.WriteString("Pass one with --quality, e.g. --quality 720p. Other lessons usually offer the same.\n")
	return b.String()
}
