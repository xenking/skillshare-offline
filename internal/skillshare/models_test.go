package skillshare

import (
	"strings"
	"testing"
)

func titles(lessons []Lesson) string {
	var out []string
	for _, l := range lessons {
		out = append(out, l.Title)
	}
	return strings.Join(out, ",")
}

func classWith(sessions ...Session) *ClassData {
	var c ClassData
	c.Embedded.Sessions.Embedded.Sessions = sessions
	return &c
}

func TestToLessonsOrder(t *testing.T) {
	tests := []struct {
		name     string
		sessions []Session
		want     string
	}{
		{
			name:     "sorted by rank when API order differs",
			sessions: []Session{{Title: "C", Rank: 3}, {Title: "A", Rank: 1}, {Title: "B", Rank: 2}},
			want:     "A,B,C",
		},
		{
			name:     "zero-based ranks",
			sessions: []Session{{Title: "B", Rank: 1}, {Title: "A", Rank: 0}},
			want:     "A,B",
		},
		{
			name:     "ranks missing, falls back to index",
			sessions: []Session{{Title: "B", Index: 2}, {Title: "A", Index: 1}, {Title: "C", Index: 3}},
			want:     "A,B,C",
		},
		{
			name:     "repeated ranks, falls back to index",
			sessions: []Session{{Title: "B", Rank: 1, Index: 1}, {Title: "A", Rank: 1, Index: 0}},
			want:     "A,B",
		},
		{
			name:     "neither usable, keeps API order",
			sessions: []Session{{Title: "X"}, {Title: "Y"}, {Title: "Z"}},
			want:     "X,Y,Z",
		},
		{
			name:     "already in order",
			sessions: []Session{{Title: "A", Rank: 1}, {Title: "B", Rank: 2}},
			want:     "A,B",
		},
		{
			name: "empty",
			want: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := titles(classWith(tt.sessions...).ToLessons()); got != tt.want {
				t.Errorf("order = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestToLessonsDoesNotReorderClassData(t *testing.T) {
	c := classWith(Session{Title: "B", Rank: 2}, Session{Title: "A", Rank: 1})
	c.ToLessons()
	if c.GetSessions()[0].Title != "B" {
		t.Error("ToLessons changed the order of the original sessions")
	}
}
