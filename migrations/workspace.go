package migrations

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
)

// Use the same schema definitions as the main workspace. Version 103 is
// installation-wide and must not be duplicated in a personal workspace.
//
//go:embed *.up.sql
var workspaceFiles embed.FS

func InitializeWorkspace(ctx context.Context, tx *sql.Tx) error {
	for version := 1; version <= 106; version++ {
		if version == 103 {
			continue
		}
		pattern := fmt.Sprintf("%d_*.up.sql", version)
		names, err := fs.Glob(workspaceFiles, pattern)
		if err != nil || len(names) != 1 {
			return fmt.Errorf("expected one migration matching %s", pattern)
		}
		data, err := workspaceFiles.ReadFile(names[0])
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, string(data)); err != nil {
			return fmt.Errorf("initialize workspace at %s: %w", names[0], err)
		}
	}
	return nil
}
