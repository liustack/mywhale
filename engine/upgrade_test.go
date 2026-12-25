package engine_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/whale"
)

// There used to be threads, asides under a message with a session of their own.
// A database with some in it opens. They are gone, and nothing of the chat, of
// the log of a long task or of what waits for the user is.
func TestThreadsFromBeforeAreTakenOut(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, says("甲方案"))
		root := w.Say(id, "有哪些办法")
		k := w.StartTask(id, "归发票", func(turn *enginetest.Turn) { turn.Say("收据里说的话"); turn.Done("归好了") })
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			turn.Ours("memory_write", remember("爱喝茶", "我爱喝茶", nil))
			turn.Ours("whale_propose", args{"name": "阿白", "duty": "管账", "message": "管账"})
			turn.Say("乙方案")
		})
		w.Say(id, "我爱喝茶，还有呢")
		session := w.Dsh.Chat(id)[0].Session
		w.Restart()
		log := func() (out []string) {
			ms, err := w.TaskMessages(ctx, k.ID, 0, 100)
			w.Must(err)
			for _, m := range ms {
				out = append(out, enginetest.Line(m))
			}
			return out
		}
		lines, worked, waits := w.Lines(id), log(), w.Waits()
		if len(worked) < 2 {
			t.Fatalf("the log of the task: %q", worked)
		}
		answer, err := w.MessagesAfter(ctx, id, root.ID, 1)
		w.Must(err)

		// The database as it was, with a thread under a message of each side. The
		// second one was cut off while it answered.
		exec := func(s string, a ...any) {
			t.Helper()
			if _, err := w.DB.Exec(s, a...); err != nil {
				t.Fatalf("%s: %v", s, err)
			}
		}
		exec(`ALTER TABLE messages RENAME COLUMN card_id TO thread_id`)
		for _, was := range []string{"whale/0005-threads", "approval/0003-threads", "memory/0005-change-thread", "engine/0006-threads"} {
			i := slices.IndexFunc(engine.Migrations, func(m db.Migration) bool { return m.ID == was })
			for _, s := range engine.Migrations[i].Stmts {
				exec(s)
			}
		}
		exec(`ALTER TABLE skills ADD COLUMN source_thread_id INTEGER NOT NULL DEFAULT 0`)
		exec(`ALTER TABLE skill_drafts ADD COLUMN thread_id INTEGER NOT NULL DEFAULT 0`)
		exec(`DELETE FROM schema_migrations WHERE id LIKE '%/%-no-threads' OR id = 'whale/0013-card'`)
		now := time.Now().UnixMilli()
		for i, under := range []int64{root.ID, answer[0].ID} {
			said, segment := int64(9001+10*i), int64(9001+i)
			for n, m := range [][3]string{{"user", "sent", "串里问的话"}, {"whale", "streaming", "串里答到一半"}, {"approval", "", "串里要批的"}} {
				exec(`INSERT INTO messages (id, whale_id, kind, body, ref, data, state, segment_id, thread_id, client_key, created_at, updated_at)
					VALUES (?, ?, ?, ?, ?, '', ?, ?, ?, '', ?, ?)`, said+int64(n), id, m[0], m[2], said, m[1], segment, under, now, now)
			}
			exec(`INSERT INTO message_attachments (message_id, path, name, mime, size) VALUES (?, '/tmp/a', 'a', 'text/plain', 1)`, said)
			exec(`INSERT INTO thread_reads (root_id, read_id) VALUES (?, ?)`, under, said)
			exec(`INSERT INTO segments (id, whale_id, task_id, thread_id, session_id, started_at, window_tokens, handoff) VALUES (?, ?, 0, ?, ?, ?, 100, '串里的交接')`,
				segment, id, under, fmt.Sprintf("aside-%d", i), now)
			exec(`INSERT INTO engine_session (segment_id, whale_id, persona, renewed) VALUES (?, ?, 'x', 0)`, segment, id)
			exec(`INSERT INTO engine_thread (root_id, whale_id, told, shown) VALUES (?, ?, 0, 0)`, under, id)
			exec(`INSERT INTO engine_mark (segment_id, mark, whale_id, upto, told) VALUES (?, 1, ?, ?, 0)`, segment, id, under)
			exec(`INSERT INTO engine_news (whale_id, text, outside, thread_id) VALUES (?, '串里的消息', 0, ?)`, id, under)
			exec(`INSERT INTO approval (id, whale_id, task_id, thread_id, kind, tool, summary, detail, choices, call_id, standing, fingerprint, status, pre_approved, created_at, decided_at)
				VALUES (?, ?, 0, ?, 'approval', 'whale_propose', '串里提的', '{"name":"x","duty":"y"}', 'null', '', 1, '', 'pending', 0, ?, 0)`, said, id, under, now)
			exec(`INSERT INTO approval_grant (request_id, whale_id, task_id, thread_id, fingerprint) VALUES (?, ?, 0, ?, 'x')`, said, id, under)
			exec(`INSERT INTO skill_drafts (whale_id, thread_id, from_id, to_id, hint, skill_id, revision, state, content, problem, created_at, updated_at)
				VALUES (?, ?, ?, ?, '', 0, 0, 'ready', '{}', '', ?, ?)`, id, under, said, said, now, now)
		}
		exec(`UPDATE memories SET message_id = 9001`)
		w.Restart()

		if got := w.Lines(id); !slices.Equal(got, lines) {
			t.Errorf("the chat:\n  %s\nwas:\n  %s", strings.Join(got, "\n  "), strings.Join(lines, "\n  "))
		}
		if got := log(); !slices.Equal(got, worked) {
			t.Errorf("the log of the task: %q, was %q", got, worked)
		}
		if got := w.Waits(); got.ID != waits.ID || got.MessageID != waits.MessageID {
			t.Errorf("waits for %+v, want %+v", got, waits)
		}
		if ms := memories(t, w, id); len(ms) != 1 || ms[0].MessageID != 0 {
			t.Errorf("memories: %+v", ms)
		}
		if ds, err := w.SkillDrafts(ctx); err != nil || len(ds) != 0 {
			t.Errorf("drafts: %+v, %v", ds, err)
		}
		s := whale.NewStore(w.DB, time.Now)
		for text, want := range map[string]int{"串里": 0, "收据": 1, "方案": 2} {
			if found, err := s.Search(ctx, whale.SearchQuery{Text: text, Limit: 10}); err != nil || len(found) != want {
				t.Errorf("%s finds %+v, %v, want %d", text, found, err, want)
			}
		}
		exec(`INSERT INTO message_search (message_search, rank) VALUES ('integrity-check', 1)`)
		for _, rows := range []string{"message_attachments", "engine_news", "approval_grant", "engine_session WHERE segment_id > 9000", "segments WHERE id > 9000"} {
			var n int
			w.Must(w.DB.QueryRow(`SELECT count(*) FROM ` + rows).Scan(&n))
			if n != 0 {
				t.Errorf("%d rows left in %s", n, rows)
			}
		}
		var left int
		w.Must(w.DB.QueryRow(`SELECT count(*) FROM sqlite_schema WHERE sql LIKE '%thread%' OR name = 'engine_mark'`).Scan(&left))
		if left != 0 {
			t.Errorf("the schema still tells of threads in %d places", left)
		}

		// The chat goes on in the session it had, and what waited can be agreed to.
		w.Say(id, "接着聊")
		if all := w.Dsh.Chat(id); all[len(all)-1].Session != session {
			t.Error("the chat is in another session")
		}
		lacks(t, "the chat is told", lastTold(w, id), "串里")
		w.Must(w.Approve(ctx, waits.ID))
		if !strings.Contains(names(w), "阿白") {
			t.Errorf("whales: %s", names(w))
		}
	})
}

// There were five switches for notifications and three limits. There are three
// and one now. What is in force after the upgrade is what the settings say, and
// nothing goes silent that was not.
func TestSettingsFromBeforeAreMadeOne(t *testing.T) {
	needs, done, routine := engine.NotifyNeedsYou, engine.NotifyTaskDone, engine.NotifyRoutineDone
	for name, c := range map[string]struct {
		muted string
		want  []engine.NotificationKind
	}{
		"never touched":     {"", nil},
		"let again":         {`[]`, nil},
		"null":              {`null`, nil},
		"some of a switch":  {`["task_failed","over_limit"]`, nil},
		"another one":       {`["needs_you","task_done"]`, []engine.NotificationKind{done}},
		"all of a switch":   {`["over_limit","routine_done","needs_you","task_failed"]`, []engine.NotificationKind{needs, routine}},
		"all there were":    {`["needs_you","task_done","task_failed","routine_done","over_limit"]`, []engine.NotificationKind{needs, done, routine}},
		"the two that stay": {`["routine_done","task_done"]`, []engine.NotificationKind{done, routine}},
	} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				exec := func(s string, a ...any) {
					t.Helper()
					if _, err := w.DB.Exec(s, a...); err != nil {
						t.Fatalf("%s: %v", s, err)
					}
				}
				if c.muted != "" {
					exec(`INSERT INTO engine_setting (key, value) VALUES ('muted', ?)`, c.muted)
				}
				exec(`INSERT INTO engine_setting (key, value) VALUES ('limits', '{"day":30000000,"task":7000000,"run":9}')`)
				exec(`DELETE FROM schema_migrations WHERE id = 'engine/0009-fewer-settings'`)
				w.Restart()
				got := settings(t, w)
				slices.Sort(got.Muted)
				want := slices.Clone(c.want)
				slices.Sort(want)
				if !slices.Equal(got.Muted, want) {
					t.Errorf("muted: %v, want %v", got.Muted, want)
				}
				if l := (engine.Limits{Day: 30_000_000, Task: 5_000_000, Run: 2_000_000}); got.Limits != l {
					t.Errorf("limits: %+v, want %+v", got.Limits, l)
				}
				id := w.NewWhale("小蓝", "")
				w.StartTask(id, "下载", func(t *enginetest.Turn) { t.Fail(engine.Offline, "") })
				tells := []string{"task_failed: 小蓝: 下载"}
				if slices.Contains(want, needs) {
					tells = nil
				}
				wantTold(t, w, tells...)
			})
		})
	}
}

// Routines used to watch only while the application was open, and nothing was
// kept of what they had seen. The first look after the upgrade takes all there
// is for old.
func TestWatchesFromBeforeTakeWhatIsThereForOld(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, dir := w.NewWhale("小蓝", ""), t.TempDir()
		put(w, dir, "a.pdf")
		r := makeRoutine(w, id, watching(dir))
		for _, s := range []string{`ALTER TABLE routines DROP COLUMN seen`, `DELETE FROM schema_migrations WHERE id = 'routine/0004-seen'`} {
			if _, err := w.DB.Exec(s); err != nil {
				t.Fatalf("%s: %v", s, err)
			}
		}
		w.Must(w.Close())
		put(w, dir, "b.pdf")
		w.Reopen()
		wantRuns(w, r.ID, "the first time after the upgrade", 0)
		put(w, dir, "c.pdf")
		wantRuns(w, r.ID, "a new file", 1)
		contains(t, "what it is told", w.Dsh.TaskChat(id)[0].Text, "changed: c.pdf.")
		w.Must(w.Close())
		put(w, dir, "d.pdf")
		w.Reopen()
		wantRuns(w, r.ID, "one that came while it was closed", 2)
	})
}
