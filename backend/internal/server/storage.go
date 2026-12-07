package server

import (
	"context"

	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/db"
)

// largestTables is how many tables are named as taking the most room.
const largestTables = 5

// TableSize is the room one table takes, its indexes included.
type TableSize struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
}

// StorageHealth is how much room there is and what is taking it.
type StorageHealth struct {
	// The disk the API runs on. The database and the file store may be on others.
	// Both are 0 when it cannot be read.
	DiskTotalBytes int64 `json:"disk_total_bytes"`
	DiskFreeBytes  int64 `json:"disk_free_bytes"`
	// What people have attached, as recorded in the database.
	AttachedFiles int64 `json:"attached_files"`
	AttachedBytes int64 `json:"attached_bytes"`
	// LargestTables is the biggest first.
	LargestTables []TableSize `json:"largest_tables"`
}

// readStorage fills in what the database knows about what is stored. The scope
// must be a platform administrator's, so that every organization's files count.
func readStorage(ctx context.Context, d Deps, scope db.Scope, s *StorageHealth) error {
	return db.InTx(ctx, d.Pool, scope, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*), coalesce(sum(size_bytes), 0) FROM attachments`).
			Scan(&s.AttachedFiles, &s.AttachedBytes); err != nil {
			return err
		}
		rows, err := tx.Query(ctx,
			`SELECT c.relname, pg_total_relation_size(c.oid)
			   FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
			  WHERE n.nspname = 'public' AND c.relkind = 'r'
			  ORDER BY 2 DESC, 1 LIMIT $1`, largestTables)
		if err != nil {
			return err
		}
		found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[TableSize])
		s.LargestTables = append(s.LargestTables, found...)
		return err
	})
}
