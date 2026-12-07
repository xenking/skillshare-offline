package skillshare

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestParseCourseURL(t *testing.T) {
	good := map[string]int{
		"https://www.skillshare.com/en/classes/3d-modeling/123456":            123456,
		"https://www.skillshare.com/classes/3d-modeling/123456":               123456,
		"https://www.skillshare.com/en/classes/3d-modeling/123456?via=search": 123456,
		"https://www.skillshare.com/en/classes/3d-modeling/123456/projects":   123456,
		"skillshare.com/en/classes/x/7":                                       7,
	}
	for in, want := range good {
		got, err := ParseCourseURL(in)
		if err != nil || got != want {
			t.Errorf("ParseCourseURL(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{
		"",
		"https://www.skillshare.com/en/classes/no-id",
		"https://www.skillshare.com/en/profile/someone/123",
		"https://example.com/en/classes/x/123",
		"https://www.skillshare.com/en/classes/x/99999999999999999999999",
	} {
		if _, err := ParseCourseURL(in); err == nil {
			t.Errorf("ParseCourseURL(%q) should fail", in)
		}
	}
}

func TestFetchClassData(t *testing.T) {
	var gotHeader http.Header
	var gotHost string
	_, tr := newRecordingServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotHeader, gotHost = r.Header.Clone(), r.Host
		switch r.URL.Path {
		case "/classes/1":
			w.Write([]byte(`{"id":1,"title":"Watercolor","_embedded":{"teacher":{"full_name":"A Teacher"},
				"sessions":{"_embedded":{"sessions":[
					{"title":"Second","rank":2,"_links":{"stream":{"href":"/sessions/2/stream"}}},
					{"title":"First","rank":1,"_links":{"stream":{"href":"/sessions/1/stream"}}}]}}}}`))
		case "/classes/401":
			w.WriteHeader(http.StatusUnauthorized)
		case "/classes/500":
			w.WriteHeader(http.StatusInternalServerError)
		case "/classes/bad":
			w.Write([]byte(`not json`))
		default:
			http.NotFound(w, r)
		}
	})
	c := NewClient("session=secret", WithTransport(tr))

	data, err := c.FetchClassData(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if data.Title != "Watercolor" || data.Embedded.Teacher.FullName != "A Teacher" {
		t.Errorf("parsed %+v", data)
	}
	lessons := data.ToLessons()
	if len(lessons) != 2 || lessons[0].Title != "First" || lessons[0].StreamURL != "/sessions/1/stream" {
		t.Errorf("lessons = %+v", lessons)
	}
	if gotHost != "api.skillshare.com" {
		t.Errorf("host = %q", gotHost)
	}
	for k, want := range map[string]string{
		"Cookie":     "session=secret",
		"User-Agent": apiUserAgent,
		"Accept":     "application/vnd.skillshare.class+json;,version=0.8",
		"Referer":    "https://www.skillshare.com/",
	} {
		if got := gotHeader.Get(k); got != want {
			t.Errorf("header %s = %q, want %q", k, got, want)
		}
	}

	for id, want := range map[int]string{
		404: "class not found",
		401: "check your cookies",
		500: "status 500",
	} {
		if _, err := c.FetchClassData(context.Background(), id); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("class %d: err = %v, want containing %q", id, err, want)
		}
	}
}

func TestFetchProjectGuide(t *testing.T) {
	var gotPath, gotQuery, gotCookie string
	_, tr := newRecordingServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery, gotCookie = r.URL.Path, r.URL.RawQuery, r.Header.Get("Cookie")
		w.Write([]byte(`{"projectGuide":{"project_guide":"<p>Do it</p>","attachments":[{"title":"Brushes","url":"https://cdn.example.net/b.zip","size":"2 MB"}]}}`))
	})
	c := NewClient("session=secret", WithTransport(tr))

	guide, err := c.FetchProjectGuide(context.Background(), "https://www.skillshare.com/en/classes/x/1?via=home")
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/en/classes/x/1/projects" || gotQuery != "format=json" {
		t.Errorf("requested %s?%s", gotPath, gotQuery)
	}
	if gotCookie != "session=secret" {
		t.Errorf("cookie = %q", gotCookie)
	}
	if guide.ProjectGuide.ProjectGuideHTML != "<p>Do it</p>" || len(guide.ProjectGuide.Attachments) != 1 {
		t.Errorf("parsed %+v", guide)
	}
}
