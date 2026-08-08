// Package dal is the data-access layer: typed queries against the SQLite store.
// The Execer/Querier interfaces let every query run against either a *sql.DB or
// a *sql.Tx, so callers choose whether to batch in a transaction.
package dal

import "database/sql"

// Execer runs a write statement.
type Execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

// Querier runs read statements.
type Querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}
