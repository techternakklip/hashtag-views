package service_test

import (
	"path/filepath"
	"testing"

	"meta-hashtag-views/internal/store"
)

func openMigrated(t *testing.T) *store.Repository {
	t.Helper()
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "ig.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return store.NewRepository(db)
}
