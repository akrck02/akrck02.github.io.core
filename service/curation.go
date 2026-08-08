package service

// Curation rules kept server-side (ported from the frontend's local gen.py per
// BACKEND-PLAN). The seed carries the existing games/featured/docs decisions; the
// sync only refreshes live fields on known repos and adds genuinely new repos as
// software. These sets guard what a sync is allowed to introduce.

// excluded repos never become projects (infra, meta, learning throwaways).
var excluded = map[string]bool{
	"akrck02":           true, // profile readme
	"akrck02.github.io": true, // the site itself
	"memories":          true,
	"learning-python":   true,
	"os-configurations": true,
}

// isExcluded reports whether a repo id should be skipped entirely.
func isExcluded(id string) bool {
	return excluded[id]
}
