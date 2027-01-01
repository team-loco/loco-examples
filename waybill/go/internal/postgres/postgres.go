// Package postgres connects to a database that can come back empty.
package postgres

import (
	"context"
	"fmt"

	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Open returns a pool that creates the schema on every new connection.
//
// The database keeps its data in the container, so a restart empties it. A restart also closes every
// connection, so the first query afterwards runs on a new one, which has put the tables back.
// Opening connects to nothing: the service starts whether or not the database is up.
func Open(ctx context.Context, url, schema string) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	config.MaxConns = 5
	config.ConnConfig.Tracer = otelpgx.NewTracer(
		otelpgx.WithTrimSQLInSpanName(), otelpgx.WithDisableAcquireTracer())
	config.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			// CREATE ... IF NOT EXISTS fails when two connections run it at once.
			if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(1)"); err != nil {
				return fmt.Errorf("lock schema: %w", err)
			}
			if _, err := tx.Exec(ctx, schema); err != nil {
				return fmt.Errorf("create schema: %w", err)
			}
			return nil
		})
	}
	return pgxpool.NewWithConfig(ctx, config)
}
