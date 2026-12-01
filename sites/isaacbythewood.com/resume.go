package main

import (
	_ "embed"
	"encoding/json"
	"net/http"
)

// The same file resume.typ reads, so the page and the PDF can't drift apart.
//
//go:embed resume/content.json
var resumeJSON []byte

const resumePDF = "/static/pdfs/resume-isaac-bythewood.pdf"

type Resume struct {
	Name     string
	Revised  string
	Titles   []string
	Location string
	// The page leaves the phone off and only the PDF carries it.
	Phone   string
	Email   string
	Links   []struct{ Label, URL string }
	Summary string
	Range   []struct{ Title, Detail string }
	Impact  []struct{ Figure, Label string }
	Roles   []struct {
		Org, Title, Dates, Text string
		Bullets                 []struct{ Label, Text string }
	}
	Skills []struct{ Label, Text string }
}

func loadResume() (Resume, error) {
	var r Resume
	err := json.Unmarshal(resumeJSON, &r)
	return r, err
}

func (s *site) resume(w http.ResponseWriter, r *http.Request) {
	data := s.page("resume", "Resume", "The resume of Isaac Bythewood, a senior solutions architect working from IBM i and legacy modernization to agentic AI.")
	for i, p := range navPages {
		if p.Href == "/about" {
			data.Num, data.Next = p.Num, navPages[(i+1)%len(navPages)]
		}
	}
	data.Resume = &s.cv
	data.ResumePDF = resumePDF
	s.renderer.Render(w, http.StatusOK, "resume.html", data)
}
