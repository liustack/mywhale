package skill_test

import (
	"context"
	"path/filepath"
	"testing"

	_ "github.com/liustack/sqlite/chinese" // the old index used it

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/skill"
)

// The skills once kept in the app go, with their drafts, who had them and their
// index, whatever was in them. Nothing is carried over.
func TestTheSkillsKeptInTheAppAreGone(t *testing.T) {
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "s.db")
	d, err := db.Open(ctx, file, skill.Migrations[:len(skill.Migrations)-1]...)
	must(t, err)
	for _, s := range []string{
		`INSERT INTO skills (name, title, description, body, everyone, source_whale_id, source_from_id, source_to_id, created_at, updated_at)
			VALUES ('weekly', '周报', '写周报时用', '先列要点', 1, 1, 0, 0, 1, 1)`,
		`INSERT INTO skill_files (skill_id, path, content) VALUES (1, 'a.md', 'x')`,
		`INSERT INTO skill_switches (skill_id, whale_id, enabled) VALUES (1, 2, 0)`,
		`INSERT INTO skill_drafts (whale_id, from_id, to_id, hint, skill_id, revision, state, content, problem, created_at, updated_at)
			VALUES (1, 0, 0, '', 0, 0, 'ready', '{}', '', 1, 1)`,
	} {
		_, err := d.Exec(s)
		must(t, err)
	}
	must(t, d.Close())
	d, err = db.Open(ctx, file, skill.Migrations...)
	must(t, err)
	defer d.Close()
	var left int
	must(t, d.QueryRow(`SELECT count(*) FROM sqlite_schema WHERE name LIKE 'skill%'`).Scan(&left))
	if left != 0 {
		t.Errorf("%d tables, indexes or triggers of skills are left", left)
	}
}
