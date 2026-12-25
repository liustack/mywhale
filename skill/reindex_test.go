package skill_test

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/skill"
)

func TestSearchInADatabaseFromBefore(t *testing.T) {
	for name, missing := range map[string][]string{
		"no camelCase": {"skill/0003-search-camelcase", "skill/0005-search-stem"},
		"no stems":     {"skill/0005-search-stem"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "s.db")
			before := slices.DeleteFunc(slices.Clone(skill.Migrations), func(m db.Migration) bool { return slices.Contains(missing, m.ID) })
			old, _, err := db.OpenUpgrading(ctx, file, dir, before...)
			must(t, err)
			s := skill.NewStore(old, time.Now)
			create(t, s, skill.Content{Name: "detect", Title: "改配置", Description: "改检测器配置时用。", Body: "看 NewDetectorConfig。"})
			create(t, s, content("weekly-report"))
			create(t, s, skill.Content{Name: "tidy", Title: "归档", Description: "Files invoices by month.", Body: "先分月。"})
			var indexed int
			must(t, old.QueryRow(`SELECT count(*) FROM skills_fts_docsize`).Scan(&indexed))
			must(t, old.Close())

			d, up, err := db.OpenUpgrading(ctx, file, dir, skill.Migrations...)
			must(t, err)
			if up.Backup == "" {
				t.Fatal("the index was made again without a backup")
			}
			s = skill.NewStore(d, time.Now)
			for query, want := range map[string]string{"detector": "detect", "周报": "weekly-report", "invoice": "tidy", "reports": "weekly-report"} {
				items, err := s.Search(ctx, query)
				must(t, err)
				if got := names(items, func(i skill.Item) string { return i.Name }); !slices.Equal(got, []string{want}) {
					t.Errorf("Search(%q) = %q, want %q", query, got, want)
				}
			}
			var after int
			must(t, d.QueryRow(`SELECT count(*) FROM skills_fts_docsize`).Scan(&after))
			if after != indexed || indexed != 3 {
				t.Errorf("%d skills indexed, there were %d", after, indexed)
			}
			_, err = d.Exec(`INSERT INTO skills_fts (skills_fts, rank) VALUES ('integrity-check', 1)`)
			must(t, err)
			must(t, d.Close())

			d, up, err = db.OpenUpgrading(ctx, file, dir, skill.Migrations...)
			must(t, err)
			defer d.Close()
			if len(up.Applied) != 0 || up.Backup != "" {
				t.Errorf("the second start did it again: %+v", up)
			}
		})
	}
}
