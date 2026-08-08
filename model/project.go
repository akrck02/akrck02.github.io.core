// Package model holds the shared data types serialized by the API. Kept
// dependency-free so dal, service and httpx can all import it without cycles.
package model

// Project mirrors the frontend's projects.json entry exactly (same JSON keys and
// optionality), so /api/projects is a drop-in for the static file.
type Project struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Language    string   `json:"language"`
	Stack       []string `json:"stack,omitempty"`
	Engine      string   `json:"engine,omitempty"`
	Stars       int      `json:"stars"`
	Tags        []string `json:"tags"`
	URL         string   `json:"url"`
	Website     string   `json:"website,omitempty"`
	Docs        string   `json:"docs,omitempty"`
	Archived    bool     `json:"archived"`
	Featured    bool     `json:"featured"`
	Platforms   []string `json:"platforms,omitempty"`
	Status      string   `json:"status,omitempty"`
	Screenshots *int     `json:"screenshots,omitempty"`
}

// Kind distinguishes the two top-level buckets in projects.json.
type Kind string

const (
	KindSoftware Kind = "software"
	KindGame     Kind = "game"
)

// ProjectsIndex is the top-level shape returned by GET /api/projects.
type ProjectsIndex struct {
	Software []Project `json:"software"`
	Games    []Project `json:"games"`
}

// Override is a hand-curated patch applied on top of a synced project so
// curation survives a GitHub re-sync. Nil fields mean "leave as-is".
type Override struct {
	ID          string
	Name        *string
	Description *string
	Featured    *bool
	Docs        *string
	Tags        []string
	Website     *string
}
