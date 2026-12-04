package store

import (
	"database/sql"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
)

func TestMigrations042And043ApplyFreshAndFrom041(t *testing.T) {
	fresh, err := Open(filepath.Join(t.TempDir(), "fresh.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()

	old, err := sql.Open("sqlite", "file:"+url.PathEscape(filepath.Join(t.TempDir(), "old.db"))+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	old.SetMaxOpenConns(1)
	defer old.Close()
	goose.SetBaseFS(migrationsFS)
	if err := goose.SetDialect("sqlite3"); err != nil {
		t.Fatal(err)
	}
	if err := goose.UpTo(old, "migrations", 41); err != nil {
		t.Fatal(err)
	}
	if err := goose.Up(old, "migrations"); err != nil {
		t.Fatal(err)
	}
	for name, db := range map[string]*sql.DB{"fresh": fresh, "from041": old} {
		v, err := goose.GetDBVersion(db)
		if err != nil || v < 43 {
			t.Fatalf("%s: version %d %v", name, v, err)
		}
		for _, tbl := range []string{"skills", "skill_sources"} {
			if _, err := db.Exec("SELECT 1 FROM " + tbl + " LIMIT 1"); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
	}
}
