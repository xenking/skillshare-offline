package skillshare

import "sort"

// ClassData represents the response from the Skillshare class API
type ClassData struct {
	ID                         int    `json:"id"`
	Title                      string `json:"title"`
	ProjectTitle               string `json:"project_title"`
	ImageHuge                  string `json:"image_huge"`
	ImageSmall                 string `json:"image_small"`
	ImageThumbnail             string `json:"image_thumbnail"`
	WebURL                     string `json:"web_url"`
	Category                   string `json:"category"`
	NumVideos                  int    `json:"num_videos"`
	TotalVideosDuration        string `json:"total_videos_duration"`
	TotalVideosDurationSeconds int    `json:"total_videos_duration_seconds"`
	Embedded                   struct {
		Teacher  Teacher  `json:"teacher"`
		Sessions Sessions `json:"sessions"`
	} `json:"_embedded"`
}

// Teacher represents the class teacher/instructor
type Teacher struct {
	ID        int    `json:"id"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	FullName  string `json:"full_name"`
	Headline  string `json:"headline"`
}

// Sessions wraps the list of video sessions
type Sessions struct {
	Embedded struct {
		Sessions []Session `json:"sessions"`
	} `json:"_embedded"`
}

// Session represents a single video lesson
type Session struct {
	ID                   int    `json:"id"`
	Index                int    `json:"index"`
	Title                string `json:"title"`
	Rank                 int    `json:"rank"`
	VideoHashedID        string `json:"video_hashed_id"`
	VideoDuration        string `json:"video_duration"`
	VideoDurationSeconds int    `json:"video_duration_seconds"`
	VideoThumbnailURL    string `json:"video_thumbnail_url"`
	IsCloudflareReady    bool   `json:"is_cloudflare_ready"`
	Links                struct {
		Self     Link `json:"self"`
		Download Link `json:"download"`
		Stream   Link `json:"stream"`
	} `json:"_links"`
}

// Link represents an API link with href
type Link struct {
	Href  string `json:"href"`
	Title string `json:"title,omitempty"`
}

// GetSessions returns all sessions/lessons from the class data
func (c *ClassData) GetSessions() []Session {
	return c.Embedded.Sessions.Embedded.Sessions
}

// Lesson is a simplified representation for downloading
type Lesson struct {
	Title     string
	StreamURL string // link to the stream endpoint that returns the HLS manifest URL
}

// ToLessons converts class data sessions to simplified Lesson structs, in
// the order the lessons appear in the class (see orderSessions).
func (c *ClassData) ToLessons() []Lesson {
	sessions := orderSessions(c.GetSessions())
	lessons := make([]Lesson, 0, len(sessions))

	for _, s := range sessions {
		lessons = append(lessons, Lesson{
			Title:     s.Title,
			StreamURL: s.Links.Stream.Href,
		})
	}

	return lessons
}

// orderSessions returns the sessions in class order. It sorts by Rank when
// every session has a different rank, otherwise by Index when every session
// has a different index. If neither field can be trusted (missing or
// repeated values), it keeps the order the API returned.
func orderSessions(in []Session) []Session {
	sessions := append([]Session(nil), in...)
	switch {
	case allDistinct(sessions, func(s Session) int { return s.Rank }):
		sort.SliceStable(sessions, func(i, j int) bool { return sessions[i].Rank < sessions[j].Rank })
	case allDistinct(sessions, func(s Session) int { return s.Index }):
		sort.SliceStable(sessions, func(i, j int) bool { return sessions[i].Index < sessions[j].Index })
	}
	return sessions
}

// allDistinct reports whether key gives a different value for every session.
func allDistinct(sessions []Session, key func(Session) int) bool {
	seen := make(map[int]bool, len(sessions))
	for _, s := range sessions {
		k := key(s)
		if seen[k] {
			return false
		}
		seen[k] = true
	}
	return true
}

// ProjectGuideResponse represents the JSON response from the class projects page
type ProjectGuideResponse struct {
	ProjectGuide ProjectGuide `json:"projectGuide"`
}

// ProjectGuide contains instructions and attachments
type ProjectGuide struct {
	Attachments      []ProjectAttachment `json:"attachments"`
	ProjectGuideHTML string              `json:"project_guide"`
}

// ProjectAttachment represents a downloadable resource from the project guide
type ProjectAttachment struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	Size  string `json:"size"`
}
