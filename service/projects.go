package service

import (
	"database/sql"
	"sort"

	"github.com/akrck02/akrck02.github.io.core/database/dal"
	"github.com/akrck02/akrck02.github.io.core/model"
)

// Projects serves the projects index from SQLite, applying curation overrides.
type Projects struct {
	db *sql.DB
}

// NewProjects builds a Projects service backed by the given database.
func NewProjects(db *sql.DB) *Projects {
	return &Projects{db: db}
}

// Index returns the full { software, games } payload, overrides applied and
// each bucket sorted featured-first then by stars (matching the frontend sort).
func (p *Projects) Index() (model.ProjectsIndex, error) {
	rows, err := dal.ListProjects(p.db)
	if err != nil {
		return model.ProjectsIndex{}, err
	}

	overrides, err := dal.ListOverrides(p.db)
	if err != nil {
		return model.ProjectsIndex{}, err
	}
	byID := make(map[string]model.Override, len(overrides))
	for _, o := range overrides {
		byID[o.ID] = o
	}

	index := model.ProjectsIndex{Software: []model.Project{}, Games: []model.Project{}}
	for _, row := range rows {
		proj := applyOverride(row.Project, byID[row.Project.ID])
		if row.Kind == model.KindGame {
			index.Games = append(index.Games, proj)
		} else {
			index.Software = append(index.Software, proj)
		}
	}

	sortProjects(index.Software)
	sortProjects(index.Games)
	return index, nil
}

func applyOverride(p model.Project, o model.Override) model.Project {
	if o.ID == "" {
		return p
	}
	if o.Name != nil {
		p.Name = *o.Name
	}
	if o.Description != nil {
		p.Description = *o.Description
	}
	if o.Featured != nil {
		p.Featured = *o.Featured
	}
	if o.Docs != nil {
		p.Docs = *o.Docs
	}
	if o.Website != nil {
		p.Website = *o.Website
	}
	if o.Tags != nil {
		p.Tags = o.Tags
	}
	return p
}

func sortProjects(items []model.Project) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Featured != items[j].Featured {
			return items[i].Featured // featured first
		}
		return items[i].Stars > items[j].Stars
	})
}
