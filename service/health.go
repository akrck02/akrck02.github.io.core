// Package service holds the business logic, grouped by domain (projects, github,
// health, and — Phase 3 — photos and images).
package service

import (
	"context"
	"database/sql"
)

// Health answers liveness/readiness questions about the service.
type Health struct {
	db *sql.DB
}

// NewHealth builds a Health service backed by the given database.
func NewHealth(db *sql.DB) *Health {
	return &Health{db: db}
}

// Check verifies the service can reach its dependencies (currently the DB).
func (h *Health) Check(ctx context.Context) error {
	if h.db == nil {
		return sql.ErrConnDone
	}
	return h.db.PingContext(ctx)
}
