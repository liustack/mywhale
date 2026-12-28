package whale

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/liustack/mywhale/db"
)

var (
	ErrMessageNotFound = errors.New("whale: no such message")
	ErrBadKind         = errors.New("whale: the kind of message does not allow this")
	ErrBadState        = errors.New("whale: the state of the message does not allow this")
	ErrBadData         = errors.New("whale: the data is not JSON")
	ErrBadCard         = errors.New("whale: a log is under the card of a long task or of a run, in the main conversation of its whale")
	ErrBadLimit        = errors.New("whale: the limit must be above 0")
	ErrBadReplaced     = errors.New("whale: only a message of the user can be rewritten, once, by another one")
)

var messagesMigration = db.Migration{ID: "whale/0002-messages", Stmts: []string{
	`CREATE TABLE messages (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		whale_id INTEGER NOT NULL,
		kind TEXT NOT NULL,
		body TEXT NOT NULL,
		ref INTEGER NOT NULL,
		data TEXT NOT NULL,
		state TEXT NOT NULL,
		segment_id INTEGER NOT NULL,
		thread_id INTEGER NOT NULL,
		client_key TEXT NOT NULL,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	)`,
	`CREATE INDEX messages_conversation ON messages (whale_id, thread_id, id)`,
	`CREATE UNIQUE INDEX messages_client_key ON messages (whale_id, client_key) WHERE client_key <> ''`,
	// For Reconcile, which would otherwise read the whole history at start.
	`CREATE INDEX messages_unfinished ON messages (state) WHERE state IN ('sending', 'streaming')`,
	`CREATE TABLE message_attachments (
		id INTEGER PRIMARY KEY,
		message_id INTEGER NOT NULL,
		path TEXT NOT NULL,
		name TEXT NOT NULL,
		mime TEXT NOT NULL,
		size INTEGER NOT NULL
	)`,
	`CREATE INDEX message_attachments_message ON message_attachments (message_id)`,
	// The newest message of the main conversation the user has seen.
	`ALTER TABLE whales ADD COLUMN read_id INTEGER NOT NULL DEFAULT 0`,
}}

var replacedMigration = db.Migration{ID: "whale/0006-replaced", Stmts: []string{
	`ALTER TABLE messages ADD COLUMN replaces INTEGER NOT NULL DEFAULT 0`,
	`ALTER TABLE messages ADD COLUMN replaced_by INTEGER NOT NULL DEFAULT 0`,
}}

// cardMigration names the column for what is left of its use, see
// Message.CardID.
var cardMigration = db.Migration{ID: "whale/0013-card", Stmts: []string{
	`ALTER TABLE messages RENAME COLUMN thread_id TO card_id`,
}}

// How large what is in the file is, 0 when that was not known.
var shapeMigration = db.Migration{ID: "whale/0016-attachment-shape", Stmts: []string{
	`ALTER TABLE message_attachments ADD COLUMN width INTEGER NOT NULL DEFAULT 0`,
	`ALTER TABLE message_attachments ADD COLUMN height INTEGER NOT NULL DEFAULT 0`,
}}

// Kind says what a line of the conversation is.
type Kind string

const (
	KindUser     Kind = "user"     // what the user said
	KindWhale    Kind = "whale"    // what the whale said
	KindTool     Kind = "tool"     // what the whale is doing with a tool
	KindApproval Kind = "approval" // card: may I
	KindQuestion Kind = "question" // card: which one
	KindTask     Kind = "task"     // card: a long task
	KindRoutine  Kind = "routine"  // card: a run of a routine
	KindOffer    Kind = "offer"    // card: a routine the whale suggests
	KindWay      Kind = "way"      // card: how to do a job from now on, which the whale suggests
	KindTrial    Kind = "trial"    // card: a routine was tried out, see SearchQuery
	KindHandoff  Kind = "handoff"  // work passed between whales
	KindFile     Kind = "file"     // files the whale hands over
	KindSystem   Kind = "system"   // notice of the application
)

// State says how far a message has come. Cards and notices have StateNone:
// the business they point at keeps their state.
type State string

const (
	StateNone State = ""

	// What the user says.
	StateSending State = "sending"
	StateSent    State = "sent"
	StateFailed  State = "failed"

	// What the whale says, and its tool activity.
	StateStreaming State = "streaming"
	StateDone      State = "done"
	StateStopped   State = "stopped"
)

// statesOf gives the states a kind may be in, or nil for an unknown kind.
func statesOf(k Kind) []State {
	switch k {
	case KindUser:
		return []State{StateSending, StateSent, StateFailed}
	case KindWhale, KindTool:
		return []State{StateStreaming, StateDone, StateStopped}
	case KindApproval, KindQuestion, KindTask, KindRoutine, KindOffer, KindWay, KindTrial, KindHandoff, KindFile, KindSystem:
		return []State{StateNone}
	}
	return nil
}

type Attachment struct {
	ID   int64 // given by the store
	Path string
	Name string
	MIME string
	Size int64
	// Width and Height are the size of the picture or the page in it, for its
	// room in the conversation. 0 is not known.
	Width, Height int
}

type Message struct {
	ID      int64
	WhaleID int64
	Kind    Kind
	Body    string
	// Ref is a row of another business, the one a card is about.
	Ref  int64
	Data json.RawMessage
	// State is one of those of the kind.
	State State
	// SegmentID is the dsh session the message belongs to, 0 for none.
	SegmentID int64
	// CardID is 0 in the main conversation. In the log of a long task or of a
	// run of a routine it is the message with the card.
	CardID int64
	// Replaces is the message the user rewrote as this one, and ReplacedBy the
	// other way round. 0 for none.
	Replaces    int64
	ReplacedBy  int64
	ClientKey   string
	Attachments []Attachment
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// NewMessage is what a message is appended with.
type NewMessage struct {
	WhaleID   int64
	Kind      Kind
	State     State
	Body      string
	Ref       int64
	Data      json.RawMessage
	SegmentID int64
	CardID    int64
	// Replaces is a message of the user that this one is another wording of.
	Replaces int64
	// ClientKey, when not empty, makes a retry safe: the whale keeps one
	// message of a key.
	ClientKey   string
	Attachments []Attachment
}

func checkData(data json.RawMessage) error {
	if len(data) > 0 && !json.Valid(data) {
		return ErrBadData
	}
	return nil
}

// Append adds a message at the end of the conversation. With a ClientKey the
// whale already has, it adds nothing and returns that message.
func (s *Store) Append(ctx context.Context, n NewMessage) (m Message, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		m, err = s.append(ctx, tx, n)
		return err
	})
	return m, err
}

func (s *Store) append(ctx context.Context, tx *sql.Tx, n NewMessage) (Message, error) {
	states := statesOf(n.Kind)
	if states == nil {
		return Message{}, ErrBadKind
	}
	if !slices.Contains(states, n.State) {
		return Message{}, ErrBadState
	}
	if err := checkData(n.Data); err != nil {
		return Message{}, err
	}
	if err := checkWhale(ctx, tx, n.WhaleID); err != nil {
		return Message{}, err
	}
	if n.CardID != 0 {
		card, err := getMessage(ctx, tx, n.CardID)
		if errors.Is(err, ErrMessageNotFound) ||
			err == nil && (card.WhaleID != n.WhaleID || card.CardID != 0 || !slices.Contains([]Kind{KindTask, KindRoutine, KindTrial}, card.Kind)) {
			return Message{}, ErrBadCard
		}
		if err != nil {
			return Message{}, err
		}
	}
	if n.SegmentID != 0 {
		g, err := getSegment(ctx, tx, `id = ?`, n.SegmentID)
		if err != nil {
			return Message{}, err
		}
		if g.WhaleID != n.WhaleID {
			return Message{}, ErrSegmentNotFound
		}
	}
	now := s.now().UnixMilli()
	res, err := tx.ExecContext(ctx, `INSERT INTO messages
		(whale_id, kind, body, ref, data, state, segment_id, card_id, replaces, client_key, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (whale_id, client_key) WHERE client_key <> '' DO NOTHING`,
		n.WhaleID, n.Kind, n.Body, n.Ref, string(n.Data), n.State, n.SegmentID, n.CardID, n.Replaces, n.ClientKey, now, now)
	if err != nil {
		return Message{}, err
	}
	added, err := res.RowsAffected()
	if err != nil {
		return Message{}, err
	}
	var id int64
	if added == 0 {
		if err := tx.QueryRowContext(ctx, `SELECT id FROM messages WHERE whale_id = ? AND client_key = ?`,
			n.WhaleID, n.ClientKey).Scan(&id); err != nil {
			return Message{}, err
		}
	} else {
		if id, err = res.LastInsertId(); err != nil {
			return Message{}, err
		}
		for _, a := range n.Attachments {
			if _, err := tx.ExecContext(ctx, `INSERT INTO message_attachments (message_id, path, name, mime, size, width, height)
				VALUES (?, ?, ?, ?, ?, ?, ?)`, id, a.Path, a.Name, a.MIME, a.Size, a.Width, a.Height); err != nil {
				return Message{}, err
			}
		}
		if n.Replaces != 0 {
			if err := replace(ctx, tx, n, id); err != nil {
				return Message{}, err
			}
		}
	}
	return getMessage(ctx, tx, id)
}

// replace marks the message that n, now stored as id, was written for.
func replace(ctx context.Context, tx *sql.Tx, n NewMessage, id int64) error {
	old, err := getMessage(ctx, tx, n.Replaces)
	if errors.Is(err, ErrMessageNotFound) {
		return ErrBadReplaced
	}
	if err != nil {
		return err
	}
	if n.Kind != KindUser || old.Kind != KindUser || old.WhaleID != n.WhaleID || old.ReplacedBy != 0 {
		return ErrBadReplaced
	}
	_, err = tx.ExecContext(ctx, `UPDATE messages SET replaced_by = ? WHERE id = ?`, id, old.ID)
	return err
}

const messageColumns = `id, whale_id, kind, body, ref, data, state, segment_id, card_id, replaces, replaced_by, client_key, created_at, updated_at`

func scanMessage(rows *sql.Rows) (Message, error) {
	var m Message
	var data string
	var created, updated int64
	err := rows.Scan(&m.ID, &m.WhaleID, &m.Kind, &m.Body, &m.Ref, &data, &m.State,
		&m.SegmentID, &m.CardID, &m.Replaces, &m.ReplacedBy, &m.ClientKey, &created, &updated)
	if data != "" {
		m.Data = json.RawMessage(data)
	}
	m.CreatedAt, m.UpdatedAt = time.UnixMilli(created), time.UnixMilli(updated)
	return m, err
}

// scanMessages reads the messages a query gives, without their attachments.
// keep says whether to take a message and whether to go on.
func scanMessages(ctx context.Context, q querier, keep func(Message) (take, more bool), tail string, args ...any) ([]Message, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+messageColumns+` FROM messages `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ms []Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		take, more := keep(m)
		if take {
			ms = append(ms, m)
		}
		if !more {
			break
		}
	}
	return ms, rows.Err()
}

func every(Message) (take, more bool) { return true, true }

func attach(ctx context.Context, q querier, ms []Message) error {
	for i := range ms {
		rows, err := q.QueryContext(ctx, `SELECT id, path, name, mime, size, width, height FROM message_attachments
			WHERE message_id = ? ORDER BY id`, ms[i].ID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var a Attachment
			if err := rows.Scan(&a.ID, &a.Path, &a.Name, &a.MIME, &a.Size, &a.Width, &a.Height); err != nil {
				rows.Close()
				return err
			}
			ms[i].Attachments = append(ms[i].Attachments, a)
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	return nil
}

func getMessage(ctx context.Context, q querier, id int64) (Message, error) {
	ms, err := scanMessages(ctx, q, every, `WHERE id = ?`, id)
	if err != nil {
		return Message{}, err
	}
	if len(ms) == 0 {
		return Message{}, ErrMessageNotFound
	}
	return ms[0], attach(ctx, q, ms)
}

func (s *Store) Message(ctx context.Context, id int64) (m Message, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		m, err = getMessage(ctx, tx, id)
		return err
	})
	return m, err
}

// Card gives the newest message of a kind that is about ref, in the log under
// cardID or with 0 in the main conversation.
func (s *Store) Card(ctx context.Context, whaleID, cardID int64, kind Kind, ref int64) (m Message, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		ms, err := scanMessages(ctx, tx, every, `WHERE whale_id = ? AND card_id = ? AND kind = ? AND ref = ? ORDER BY id DESC LIMIT 1`,
			whaleID, cardID, kind, ref)
		if err != nil {
			return err
		}
		if len(ms) == 0 {
			return ErrMessageNotFound
		}
		m = ms[0]
		return attach(ctx, tx, ms)
	})
	return m, err
}

// change reads a message, lets f judge and alter it, and writes back what
// may change after a message is appended.
func (s *Store) change(ctx context.Context, id int64, f func(m *Message) error) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		return s.changeIn(ctx, tx, id, f)
	})
}

// changeIn is change in a transaction of the caller.
func (s *Store) changeIn(ctx context.Context, tx *sql.Tx, id int64, f func(m *Message) error) error {
	m, err := getMessage(ctx, tx, id)
	if err != nil {
		return err
	}
	before := m
	if err := f(&m); err != nil {
		return err
	}
	// Only the columns that changed are named, so that the search
	// index is not rewritten for nothing.
	sets, args := []string{"updated_at = ?"}, []any{s.now().UnixMilli()}
	if m.Body != before.Body {
		sets, args = append(sets, "body = ?"), append(args, m.Body)
	}
	if m.State != before.State {
		sets, args = append(sets, "state = ?"), append(args, m.State)
	}
	if string(m.Data) != string(before.Data) {
		sets, args = append(sets, "data = ?"), append(args, string(m.Data))
	}
	_, err = tx.ExecContext(ctx, `UPDATE messages SET `+strings.Join(sets, ", ")+` WHERE id = ?`, append(args, id)...)
	return err
}

// SaveStreaming stores what a reply in progress says so far.
func (s *Store) SaveStreaming(ctx context.Context, id int64, body string) error {
	return s.change(ctx, id, func(m *Message) error {
		if m.State != StateStreaming {
			return ErrBadState
		}
		m.Body = body
		return nil
	})
}

// FinishReply ends a reply in progress as StateDone or StateStopped.
func (s *Store) FinishReply(ctx context.Context, id int64, body string, state State) error {
	if state != StateDone && state != StateStopped {
		return ErrBadState
	}
	return s.change(ctx, id, func(m *Message) error {
		if m.State != StateStreaming {
			return ErrBadState
		}
		m.Body, m.State = body, state
		return nil
	})
}

// FinishTool ends a line of tool activity as StateDone or StateStopped, with
// all that is known of the call now.
func (s *Store) FinishTool(ctx context.Context, id int64, data json.RawMessage, state State) error {
	if state != StateDone && state != StateStopped {
		return ErrBadState
	}
	if err := checkData(data); err != nil {
		return err
	}
	return s.change(ctx, id, func(m *Message) error {
		if m.Kind != KindTool {
			return ErrBadKind
		}
		if m.State != StateStreaming {
			return ErrBadState
		}
		m.Data, m.State = data, state
		return nil
	})
}

// SetSendState moves a message of the user from sending to sent or failed,
// from failed back to sending for another try, and from sent to failed when it
// turns out that the whale never read it.
func (s *Store) SetSendState(ctx context.Context, id int64, state State) error {
	return s.change(ctx, id, func(m *Message) error {
		ok := m.Kind == KindUser &&
			(m.State == StateSending && (state == StateSent || state == StateFailed) ||
				m.State == StateSent && state == StateFailed ||
				m.State == StateFailed && state == StateSending)
		if !ok {
			return ErrBadState
		}
		m.State = state
		return nil
	})
}

// UpdateCard replaces the text and data of a card or a notice. What the user
// and the whale said, and tool activity, have their own ways.
func (s *Store) UpdateCard(ctx context.Context, id int64, body string, data json.RawMessage) error {
	if err := checkData(data); err != nil {
		return err
	}
	return s.change(ctx, id, func(m *Message) error {
		if !slices.Equal(statesOf(m.Kind), []State{StateNone}) {
			return ErrBadKind
		}
		m.Body, m.Data = body, data
		return nil
	})
}

// Before gives the limit messages that come before the message before, or the
// newest ones for 0, oldest first. They are of the log under cardID, or with 0
// of the main conversation.
func (s *Store) Before(ctx context.Context, whaleID, cardID, before int64, limit int) ([]Message, error) {
	ms, err := s.page(ctx, limit, `WHERE whale_id = ? AND card_id = ? AND (? = 0 OR id < ?) ORDER BY id DESC LIMIT ?`,
		whaleID, cardID, before, before, limit)
	slices.Reverse(ms)
	return ms, err
}

// After gives the limit messages that come after the message after, or the
// oldest ones for 0, oldest first, from where Before does.
func (s *Store) After(ctx context.Context, whaleID, cardID, after int64, limit int) ([]Message, error) {
	return s.page(ctx, limit, `WHERE whale_id = ? AND card_id = ? AND id > ? ORDER BY id LIMIT ?`,
		whaleID, cardID, after, limit)
}

func (s *Store) page(ctx context.Context, limit int, tail string, args ...any) (ms []Message, err error) {
	if limit <= 0 {
		return nil, ErrBadLimit
	}
	err = s.read(ctx, func(tx *sql.Tx) error {
		if ms, err = scanMessages(ctx, tx, every, tail, args...); err != nil {
			return err
		}
		return attach(ctx, tx, ms)
	})
	return ms, err
}

// Summary is what the list of whales shows of one. The fields of the message
// are zero for a whale with nothing to show.
type Summary struct {
	WhaleID   int64
	MessageID int64
	Kind      Kind
	Text      string // on one line
	At        time.Time
	Unread    int
}

const summaryRunes = 200

// Summaries gives the summary of every whale by its number. Tool activity and
// logs do not show. Unread counts what the whales brought, finished.
func (s *Store) Summaries(ctx context.Context) (map[int64]Summary, error) {
	out := map[int64]Summary{}
	err := s.read(ctx, func(tx *sql.Tx) error {
		ws, err := scanWhales(ctx, tx, ``)
		if err != nil {
			return err
		}
		for _, w := range ws {
			sum := Summary{WhaleID: w.ID}
			ms, err := scanMessages(ctx, tx, every, `WHERE whale_id = ? AND card_id = 0 AND kind <> 'tool'
				AND trim(body, char(32, 9, 10, 13)) <> '' ORDER BY id DESC LIMIT 1`, w.ID)
			if err != nil {
				return err
			}
			if len(ms) == 1 {
				sum.MessageID, sum.Kind, sum.At = ms[0].ID, ms[0].Kind, ms[0].CreatedAt
				sum.Text = oneLine(ms[0].Body)
				if r := []rune(sum.Text); len(r) > summaryRunes {
					sum.Text = string(r[:summaryRunes])
				}
			}
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM messages
				WHERE whale_id = ? AND card_id = 0 AND id > (SELECT read_id FROM whales WHERE id = ?)
				AND kind NOT IN ('user', 'tool', 'system') AND state <> 'streaming'`, w.ID, w.ID).Scan(&sum.Unread); err != nil {
				return err
			}
			out[w.ID] = sum
		}
		return nil
	})
	return out, err
}

// Unseen is what came to a whale since the user was last there.
type Unseen struct {
	// After is where they left: the last message they have seen, see MarkRead,
	// and what they said themselves right after it. What they said further down
	// does not mean that they saw what is above: it can be said without the chat.
	After int64
	// Newest is the last message there is to see, 0 for none. A reply that is
	// being written is not: it may end when they are gone.
	Newest   int64
	Messages []Message
}

// Unseen gives the messages of these kinds that the user has not seen, the
// oldest first. The logs of the long tasks count as well.
func (s *Store) Unseen(ctx context.Context, whaleID int64, kinds ...Kind) (out Unseen, err error) {
	in, err := json.Marshal(kinds)
	if err != nil {
		return out, err
	}
	err = s.read(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `SELECT
			max(read_id, (SELECT coalesce(max(id), 0) FROM messages WHERE whale_id = whales.id AND card_id = 0 AND kind = 'user'
				AND NOT EXISTS (SELECT 1 FROM messages AS other WHERE other.whale_id = whales.id AND other.card_id = 0
					AND other.kind <> 'user' AND other.id > whales.read_id AND other.id < messages.id))),
			(SELECT coalesce(max(id), 0) FROM messages WHERE whale_id = whales.id AND NOT EXISTS (SELECT 1 FROM messages AS live
				WHERE live.whale_id = whales.id AND live.card_id = 0 AND live.kind = 'whale' AND live.state = 'streaming' AND live.id <= messages.id))
			FROM whales WHERE id = ?`, whaleID).Scan(&out.After, &out.Newest); errors.Is(err, sql.ErrNoRows) {
			return ErrWhaleNotFound
		} else if err != nil {
			return err
		}
		out.Messages, err = scanMessages(ctx, tx, every, `WHERE whale_id = ? AND id > ? AND kind IN (SELECT value FROM json_each(?)) ORDER BY id`, whaleID, out.After, string(in))
		return err
	})
	return out, err
}

// MarkRead says the user has seen the conversation up to messageID. The mark
// never moves back.
func (s *Store) MarkRead(ctx context.Context, whaleID, messageID int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		m, err := getMessage(ctx, tx, messageID)
		if err != nil {
			return err
		}
		if m.WhaleID != whaleID {
			return ErrMessageNotFound
		}
		_, err = tx.ExecContext(ctx, `UPDATE whales SET read_id = max(read_id, ?) WHERE id = ?`, messageID, whaleID)
		return err
	})
}

// Reconciled lists the messages Reconcile ended.
type Reconciled struct {
	Stopped []int64 // were streaming
	Failed  []int64 // were sending
}

// Reconcile ends what was under way when the application last quit, and gives
// a look to whales of older versions that have none. Call it at start, before
// anything is sent.
func (s *Store) Reconcile(ctx context.Context) (Reconciled, error) {
	var r Reconciled
	err := s.write(ctx, func(tx *sql.Tx) error {
		now := s.now().UnixMilli()
		end := func(from, to State) ([]int64, error) {
			// from is written into the statement so that the partial
			// index applies.
			rows, err := tx.QueryContext(ctx, `UPDATE messages SET state = ?, updated_at = ?
				WHERE state = '`+string(from)+`' RETURNING id`, to, now)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			var ids []int64
			for rows.Next() {
				var id int64
				if err := rows.Scan(&id); err != nil {
					return nil, err
				}
				ids = append(ids, id)
			}
			slices.Sort(ids)
			return ids, rows.Err()
		}
		var err error
		if r.Stopped, err = end(StateStreaming, StateStopped); err != nil {
			return err
		}
		if r.Failed, err = end(StateSending, StateFailed); err != nil {
			return err
		}
		return giveLooks(ctx, tx)
	})
	return r, err
}

// oneLine folds every run of white space into one space.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// FindUserQuote finds the newest message of the user to the whale that holds
// quote word for word, but for the amount of white space. Memory relies on it
// to tell what the user really said, so it must not get any looser.
func (s *Store) FindUserQuote(ctx context.Context, whaleID int64, quote string) (messageID int64, ok bool, err error) {
	quote = oneLine(quote)
	if quote == "" {
		return 0, false, nil
	}
	err = s.read(ctx, func(tx *sql.Tx) error {
		_, err := scanMessages(ctx, tx, func(m Message) (bool, bool) {
			if strings.Contains(oneLine(m.Body), quote) {
				messageID, ok = m.ID, true
			}
			return false, !ok
		}, `WHERE whale_id = ? AND kind = 'user' ORDER BY id DESC`, whaleID)
		return err
	})
	return messageID, ok, err
}

// RecentVerbatim gives the newest of what was said in the main conversation,
// at most budget characters in all, oldest first. It is what a new session is
// told, without what the user rewrote. The user's words take the budget first, the whale's what is left.
// Each side stops at the first message that does not fit, so that no hole is
// left, but passes over one larger than the whole budget: one long paste must
// not hide everything before it.
func (s *Store) RecentVerbatim(ctx context.Context, whaleID int64, budget int) ([]Message, error) {
	var out []Message
	err := s.read(ctx, func(tx *sql.Tx) (err error) {
		out, err = verbatim(ctx, tx, budget, `whale_id = ? AND card_id = 0 AND replaced_by = 0`, whaleID)
		return err
	})
	return out, err
}

// verbatim is the rule of RecentVerbatim on the messages where allows.
func verbatim(ctx context.Context, tx *sql.Tx, budget int, where string, args ...any) ([]Message, error) {
	var out []Message
	left := budget
	fit := func(m Message) (bool, bool) {
		n := utf8.RuneCountInString(m.Body)
		if n > left {
			return false, n > budget
		}
		left -= n
		return true, true
	}
	for _, who := range []string{`kind = 'user' AND state = 'sent'`, `kind = 'whale' AND state <> 'streaming'`} {
		ms, err := scanMessages(ctx, tx, fit, `WHERE body <> '' AND `+who+` AND `+where+` ORDER BY id DESC`, args...)
		if err != nil {
			return nil, err
		}
		out = append(out, ms...)
	}
	slices.SortFunc(out, func(a, b Message) int { return cmp.Compare(a.ID, b.ID) })
	return out, attach(ctx, tx, out)
}
