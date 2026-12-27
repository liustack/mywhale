package whale

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/width"

	"github.com/liustack/mywhale/db"
)

// MaxName is how many characters a name may have. It is the one limit for all
// who give names: the user, a whale, and the application.
const MaxName = 20

var (
	ErrNameTooLong = fmt.Errorf("whale: a name has at most %d characters", MaxName)
	// ErrSettled refuses a whale that writes for a second time what it looks
	// after, without the user having asked for it.
	ErrSettled = errors.New("whale: what it looks after is settled")
	// ErrByUser is an ErrSettled because the user has settled it.
	ErrByUser = fmt.Errorf("%w by the user", ErrSettled)
	// ErrBegun refuses to begin a whale with a message that began one before.
	ErrBegun = errors.New("whale: this message has begun a whale already")
	// ErrHalf refuses a whale that writes down for the first time what it is
	// called or what it looks after, and not both.
	ErrHalf = errors.New("whale: the first time it writes both its name and its goal")
	// ErrCountsByUser refuses a whale that changes how its goal counts, which
	// the user has set.
	ErrCountsByUser = errors.New("whale: the user has set how the goal counts")
)

var matterMigration = db.Migration{ID: "whale/0011-matter", Stmts: []string{
	// Whether the name and the duty are the user's. Those from before all are,
	// and an empty duty then is one the user left out.
	`ALTER TABLE whales ADD COLUMN name_by_user INTEGER NOT NULL DEFAULT 1`,
	`ALTER TABLE whales ADD COLUMN duty_by_user INTEGER NOT NULL DEFAULT 1`,
	// The key of what it was made for, the message it began with or a proposal,
	// so that it is made once. Empty for none.
	`ALTER TABLE whales ADD COLUMN made_for TEXT NOT NULL DEFAULT ''`,
	`CREATE UNIQUE INDEX whales_made_for ON whales (made_for) WHERE made_for <> ''`,
}}

// Unsettled says that the whale has yet to find out what it looks after.
func (w Whale) Unsettled() bool { return !w.Primary && w.Duty == "" && !w.DutyByUser }

// Beginning is a whale that comes with the first thing the user says to it.
type Beginning struct {
	ID          int64  // from ReserveID
	Key         string // of the message, see NewMessage.ClientKey
	Text        string
	Attachments []Attachment
	Seed        string // of its look
	Folders     []string
}

// ReserveID gives the number of a whale that is to be. Nobody else gets it.
func (s *Store) ReserveID(ctx context.Context) (id int64, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		id, err = nextID(ctx, tx)
		return err
	})
	return id, err
}

// nextID takes the next number of the table. AUTOINCREMENT goes on from the row
// that is kept here for it, which is there once the table had a row.
func nextID(ctx context.Context, tx *sql.Tx) (id int64, err error) {
	if _, err := tx.ExecContext(ctx, `INSERT INTO sqlite_sequence (name, seq)
		SELECT 'whales', 0 WHERE NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = 'whales')`); err != nil {
		return 0, err
	}
	err = tx.QueryRowContext(ctx, `UPDATE sqlite_sequence SET seq = seq + 1 WHERE name = 'whales' RETURNING seq`).Scan(&id)
	return id, err
}

// Begin adds a whale together with its first message, which is on its way.
// also writes what others keep of a new whale, in the same transaction. Its
// name is made from the message until it has a better one.
func (s *Store) Begin(ctx context.Context, b Beginning, also func(tx *sql.Tx) error) (w Whale, m Message, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		if _, err := getWhale(ctx, tx, `made_for = ?`, b.Key); !errors.Is(err, ErrWhaleNotFound) {
			return errors.Join(ErrBegun, err)
		}
		files := make([]string, len(b.Attachments))
		for i, a := range b.Attachments {
			files[i] = a.Name
		}
		name, key, err := freeName(ctx, tx, b.Text, files)
		if err != nil {
			return err
		}
		look, err := newLook(ctx, tx, b.Seed)
		if err != nil {
			return err
		}
		if err := insertWhale(ctx, tx, Whale{ID: b.ID, Name: name, Look: look, Permission: PermissionWorkspaceWrite, CreatedAt: s.now()}, key, b.Key); err != nil {
			return err
		}
		if err := setFolders(ctx, tx, b.ID, b.Folders); err != nil {
			return err
		}
		if w, err = getWhale(ctx, tx, `id = ?`, b.ID); err != nil {
			return err
		}
		if m, err = s.append(ctx, tx, NewMessage{WhaleID: b.ID, Kind: KindUser, State: StateSending, Body: b.Text, ClientKey: b.Key, Attachments: b.Attachments}); err != nil {
			return err
		}
		return also(tx)
	})
	return w, m, err
}

// Begun gives the whale that began with a message, and that message.
func (s *Store) Begun(ctx context.Context, key string) (w Whale, m Message, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		if w, err = getWhale(ctx, tx, `made_for = ?`, key); err != nil {
			return err
		}
		var id int64
		if err := tx.QueryRowContext(ctx, `SELECT id FROM messages WHERE whale_id = ? AND client_key = ?`, w.ID, key).Scan(&id); err != nil {
			return err
		}
		m, err = getMessage(ctx, tx, id)
		return err
	})
	return w, m, err
}

// Matter is what a whale writes about itself. Empty fields stay as they are.
type Matter struct {
	Name, Duty string
	// Kind and DoneWhen are how the goal counts.
	Kind     DutyKind
	DoneWhen string
	// Asked says that the user wants it so. Else it is the whale's own idea,
	// which it may have once for the name and the goal, and for how that counts
	// as long as the user has not set it.
	Asked bool
}

// TakeOn has a whale write what it is called and what it looks after, and gives
// it as it was and as it is. What the user has settled stays, unless they ask:
// ErrByUser when nothing is left to write, or else the name alone stays. The
// first time both a name and a goal are needed, ErrHalf. How the goal counts
// needs a goal, ErrNoGoal, and stays when the user set it, ErrCountsByUser.
// A name or a goal the same as before is no change.
//
// line is asked for the message in the chat that says so, which is appended in
// the same transaction, so that no change is kept without it. It gives false
// when there is nothing to say, and m is then the zero Message.
func (s *Store) TakeOn(ctx context.Context, id int64, t Matter, line func(was, now Whale) (NewMessage, bool)) (was, now Whale, m Message, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		if was, err = getWhale(ctx, tx, `id = ?`, id); err != nil {
			return err
		}
		if t.Name == was.Name {
			t.Name = ""
		}
		if t.Duty == was.Duty {
			t.Duty = ""
		}
		counts := t.Kind != "" || t.DoneWhen != ""
		first := was.Unsettled()
		if !t.Asked {
			switch {
			case first && (t.Name == "" && !was.NameByUser || t.Duty == ""):
				return ErrHalf
			case first:
			case t.Name == "" && t.Duty == "":
			case was.DutyByUser:
				return ErrByUser
			default:
				return ErrSettled
			}
			if first && was.NameByUser {
				t.Name = ""
			}
			if counts && !first && was.CountsByUser {
				return ErrCountsByUser
			}
		}
		now = was
		if t.Duty != "" {
			now.Duty, now.DutyByUser = t.Duty, false
		}
		if t.Name != "" {
			now.Name, now.NameByUser = t.Name, t.Asked
		}
		if counts && !now.HasGoal() {
			return ErrNoGoal
		}
		if t.Kind != "" {
			now.DutyKind, now.CountsByUser = t.Kind, false
		}
		if t.DoneWhen != "" {
			now.DoneWhen, now.CountsByUser = t.DoneWhen, false
		}
		if err := updateWhale(ctx, tx, was, &now); err != nil {
			return err
		}
		n, ok := line(was, now)
		if !ok {
			return nil
		}
		n.WhaleID = id
		m, err = s.append(ctx, tx, n)
		return err
	})
	return was, now, m, err
}

// ErrMovedOn refuses to take back a change that is not the last one any more:
// what it changed was changed again since.
var ErrMovedOn = errors.New("whale: it was changed again since")

// Change is what a whale changed about itself, each part as it was and as it
// became. A part that is the same in both was not changed.
type Change struct {
	Name, WasName         string
	Duty, WasDuty         string
	Kind, WasKind         DutyKind
	DoneWhen, WasDoneWhen string
}

// Revert takes back a change a whale made about itself and gives the whale as
// it is then. The parts it changed must be as it left them, or else it is
// ErrMovedOn and nothing is written. What is put back is the user's. line is the
// message in the chat that told of the change, whose data becomes data in the
// same transaction.
func (s *Store) Revert(ctx context.Context, id, line int64, c Change, data json.RawMessage) (now Whale, err error) {
	if err := checkData(data); err != nil {
		return Whale{}, err
	}
	err = s.write(ctx, func(tx *sql.Tx) error {
		was, err := getWhale(ctx, tx, `id = ?`, id)
		if err != nil {
			return err
		}
		now = was
		if c.Name != c.WasName {
			if was.Name != c.Name {
				return ErrMovedOn
			}
			now.Name, now.NameByUser = c.WasName, true
		}
		if c.Duty != c.WasDuty {
			if was.Duty != c.Duty {
				return ErrMovedOn
			}
			now.Duty, now.DutyByUser = c.WasDuty, true
		}
		if c.Kind != c.WasKind || c.DoneWhen != c.WasDoneWhen {
			if was.DutyKind != c.Kind || was.DoneWhen != c.DoneWhen {
				return ErrMovedOn
			}
			now.DutyKind, now.DoneWhen, now.CountsByUser = c.WasKind, c.WasDoneWhen, true
		}
		if err := updateWhale(ctx, tx, was, &now); err != nil {
			return err
		}
		return s.changeIn(ctx, tx, line, func(m *Message) error {
			if m.WhaleID != id || m.Kind != KindSystem {
				return ErrMessageNotFound
			}
			m.Data = data
			return nil
		})
	})
	return now, err
}

// nameWidth is how wide a name made from a message may be, in columns: a Latin
// letter takes one, a Chinese character two. It is half a line of the list.
const nameWidth = 14

// freeName makes a name nobody has from the first message to a whale.
func freeName(ctx context.Context, q querier, text string, files []string) (name, key string, err error) {
	about := headline(text, files)
	for n := 1; ; n++ {
		end := ""
		if n > 1 {
			end = fmt.Sprintf(" %d", n)
		}
		name, key, err := foldName(shorten(about, nameWidth-len(end)) + end)
		if err != nil {
			return "", "", err
		}
		if err := checkNameFree(ctx, q, key, 0); !errors.Is(err, ErrNameTaken) {
			return name, key, err
		}
	}
}

// headline is what a message is about at first sight: its first line that says
// something, or else the name of its first file.
func headline(text string, files []string) string {
	for line := range strings.Lines(text) {
		if line = tidyLine(line); strings.ContainsFunc(line, isWord) {
			return line
		}
	}
	if len(files) > 0 {
		name := filepath.Base(files[0])
		if stem := tidyLine(strings.TrimSuffix(name, filepath.Ext(name))); stem != "" {
			return stem
		}
		if name = tidyLine(name); name != "" {
			return name
		}
	}
	for line := range strings.Lines(text) {
		if line = tidyLine(line); line != "" {
			return line
		}
	}
	return "…"
}

// lookAt is how many characters of a line count for a name. A paste can have
// one line of any length.
const lookAt = 200

// tidyLine gives the beginning of a line without the marks of Markdown in front
// and what cannot be seen.
func tidyLine(line string) string {
	var b strings.Builder
	n := 0
	for _, r := range line {
		if n == lookAt {
			break
		}
		if n++; unicode.IsSpace(r) {
			b.WriteByte(' ')
		} else if unicode.IsPrint(r) || r == zeroWidthJoiner {
			b.WriteRune(r)
		}
	}
	line = strings.TrimLeft(oneLine(b.String()), "#>*-+`~= ")
	// i18n: the marks at the end of a sentence in both languages
	return strings.TrimRight(line, "*`~=。.!！,，:： ")
}

const zeroWidthJoiner = '\u200d'

func isWord(r rune) bool { return !unicode.IsPunct(r) && !unicode.IsSpace(r) }

// joins says that a character belongs to the one before it.
func joins(r rune) bool { return unicode.Is(unicode.M, r) || r == zeroWidthJoiner }

func columns(r rune) int {
	switch width.LookupRune(r).Kind() {
	case width.EastAsianWide, width.EastAsianFullwidth:
		return 2
	}
	return 1
}

// shorten cuts a line to some columns, not within a Latin word if that leaves
// enough, and not within a character that is made of several.
func shorten(line string, most int) string {
	used, end := 0, 0
	for i, r := range line {
		if used += columns(r); used > most-1 && end == 0 {
			end = max(i, 1)
		}
	}
	if used <= most {
		return line
	}
	for end > 0 {
		next, _ := utf8.DecodeRuneInString(line[end:])
		last, size := utf8.DecodeLastRuneInString(line[:end])
		if !joins(next) && last != zeroWidthJoiner || size == end {
			break
		}
		end -= size
	}
	kept := line[:end]
	if next, _ := utf8.DecodeRuneInString(line[end:]); columns(next) == 1 && isWord(next) {
		if i := strings.LastIndexByte(kept, ' '); i > most/3 {
			kept = kept[:i]
		}
	}
	// i18n: the marks within a sentence in both languages
	return strings.TrimRight(kept, " ,，、:：;；") + "…"
}
