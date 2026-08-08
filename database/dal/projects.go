package dal

import (
	"database/sql"
	"encoding/json"

	"github.com/akrck02/akrck02.github.io.core/model"
)

// jsonArray marshals a string slice to a JSON text column ("[]" when empty).
func jsonArray(v []string) string {
	if len(v) == 0 {
		return "[]"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}

// parseArray unmarshals a JSON text column back to a string slice (never nil).
func parseArray(s sql.NullString) []string {
	if !s.Valid || s.String == "" {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal([]byte(s.String), &out); err != nil {
		return []string{}
	}
	return out
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullInt(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

// UpsertProject writes a project fully, replacing any existing row for its id.
func UpsertProject(exec Execer, p model.Project, kind model.Kind) error {
	_, err := exec.Exec(
		`INSERT INTO projects
		  (id, kind, name, description, language, stack, engine, stars, tags, url,
		   website, docs, archived, featured, platforms, status, screenshots, updated_at)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?, datetime('now'))
		 ON CONFLICT(id) DO UPDATE SET
		   kind=excluded.kind, name=excluded.name, description=excluded.description,
		   language=excluded.language, stack=excluded.stack, engine=excluded.engine,
		   stars=excluded.stars, tags=excluded.tags, url=excluded.url,
		   website=excluded.website, docs=excluded.docs, archived=excluded.archived,
		   featured=excluded.featured, platforms=excluded.platforms, status=excluded.status,
		   screenshots=excluded.screenshots, updated_at=datetime('now')`,
		p.ID, string(kind), p.Name, p.Description, p.Language,
		jsonArray(p.Stack), nullStr(p.Engine), p.Stars, jsonArray(p.Tags), p.URL,
		nullStr(p.Website), nullStr(p.Docs), boolToInt(p.Archived), boolToInt(p.Featured),
		jsonArray(p.Platforms), nullStr(p.Status), nullInt(p.Screenshots),
	)
	return err
}

// UpdateLiveFields refreshes only the volatile GitHub-owned fields (stars,
// pushed_at, archived), leaving all curated fields (description, name, kind,
// featured, docs, engine, platforms, screenshots, website, language) untouched.
// Returns the number of rows affected (0 = id not present in the table).
func UpdateLiveFields(exec Execer, id string, stars int, archived bool, pushedAt string) (int64, error) {
	res, err := exec.Exec(
		`UPDATE projects SET
		   stars=?, archived=?, pushed_at=?, updated_at=datetime('now')
		 WHERE id=?`,
		stars, boolToInt(archived), nullStr(pushedAt), id,
	)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ProjectRow is a project plus its kind, as stored.
type ProjectRow struct {
	Project model.Project
	Kind    model.Kind
}

// ListProjects returns every stored project with its kind.
func ListProjects(q Querier) ([]ProjectRow, error) {
	rows, err := q.Query(
		`SELECT id, kind, name, description, language, stack, engine, stars, tags, url,
		        website, docs, archived, featured, platforms, status, screenshots
		 FROM projects`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ProjectRow
	for rows.Next() {
		var (
			p                                  model.Project
			kind                               string
			stack, engine, tags, website, docs sql.NullString
			platforms, status                  sql.NullString
			archived, featured                 int
			screenshots                        sql.NullInt64
		)
		if err := rows.Scan(
			&p.ID, &kind, &p.Name, &p.Description, &p.Language, &stack, &engine, &p.Stars,
			&tags, &p.URL, &website, &docs, &archived, &featured, &platforms, &status, &screenshots,
		); err != nil {
			return nil, err
		}
		p.Stack = parseArray(stack)
		p.Tags = parseArray(tags)
		p.Platforms = parseArray(platforms)
		p.Engine = engine.String
		p.Website = website.String
		p.Docs = docs.String
		p.Status = status.String
		p.Archived = archived != 0
		p.Featured = featured != 0
		if screenshots.Valid {
			n := int(screenshots.Int64)
			p.Screenshots = &n
		}
		out = append(out, ProjectRow{Project: p, Kind: model.Kind(kind)})
	}
	return out, rows.Err()
}

// ListOverrides returns every curation override.
func ListOverrides(q Querier) ([]model.Override, error) {
	rows, err := q.Query(
		`SELECT id, name, description, featured, docs, tags, website FROM project_overrides`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Override
	for rows.Next() {
		var (
			o                         model.Override
			name, desc, docs, website sql.NullString
			tags                      sql.NullString
			featured                  sql.NullInt64
		)
		if err := rows.Scan(&o.ID, &name, &desc, &featured, &docs, &tags, &website); err != nil {
			return nil, err
		}
		if name.Valid {
			o.Name = &name.String
		}
		if desc.Valid {
			o.Description = &desc.String
		}
		if docs.Valid {
			o.Docs = &docs.String
		}
		if website.Valid {
			o.Website = &website.String
		}
		if featured.Valid {
			b := featured.Int64 != 0
			o.Featured = &b
		}
		if tags.Valid && tags.String != "" {
			o.Tags = parseArray(tags)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// CountProjects reports how many projects are stored (used to gate seeding).
func CountProjects(q Querier) (int, error) {
	var n int
	err := q.QueryRow(`SELECT COUNT(*) FROM projects`).Scan(&n)
	return n, err
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
