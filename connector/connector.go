// Package connector keeps the outside tools the user has connected: MCP
// servers, started as a program on this computer or reached over HTTP. It owns
// their definitions, which whale has which one, the tools each was found to
// offer at the last check, and the rows that make dsh connect them.
//
// Secrets go to the keychain and never to the database, nor to dsh.
//
// dsh does not reach a connector by itself. It is told of the Relay, which calls
// the tools and keeps to what the user allows.
//
// The package does not start dsh or write its configuration. It does not know
// whales beyond their numbers.
package connector

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liustack/mywhale/db"
)

var (
	ErrNotFound    = errors.New("connector: no such connector or tool")
	ErrNameTaken   = errors.New("connector: another connector has this name")
	ErrDefinition  = errors.New("connector: this cannot be a connector")
	ErrPlainSecret = errors.New("connector: a secret belongs in a value marked as one")
	ErrInsecure    = errors.New("connector: a secret is only sent over https, or to this computer")
	ErrChanged     = errors.New("connector: the connector was changed during the check")
	ErrSecretLeft  = errors.New("connector: done, but a secret no longer used is still in the keychain")
)

var errOwn = fmt.Errorf("%w: only the application makes its own", ErrDefinition)

// Migrations make the tables of this package.
var Migrations = []db.Migration{{ID: "connector/0001-tables", Stmts: []string{
	// revision grows with every change of the definition. checked_at is 0
	// from then until the next check.
	`CREATE TABLE connectors (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL UNIQUE,
		title TEXT NOT NULL,
		builtin TEXT NOT NULL,
		transport TEXT NOT NULL,
		command TEXT NOT NULL,
		args TEXT NOT NULL,
		url TEXT NOT NULL,
		everyone INTEGER NOT NULL,
		revision INTEGER NOT NULL DEFAULT 1,
		tools TEXT NOT NULL DEFAULT '[]',
		checked_at INTEGER NOT NULL DEFAULT 0,
		problem TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	)`,
	// The value of a secret is empty here, and in the keychain under the
	// number of the row. A row of connector 0 is a secret nothing uses, or
	// not yet: Sweep takes it out of the keychain.
	`CREATE TABLE connector_values (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		connector_id INTEGER NOT NULL,
		position INTEGER NOT NULL,
		name TEXT NOT NULL,
		value TEXT NOT NULL,
		secret INTEGER NOT NULL
	)`,
	`CREATE INDEX connector_values_connector ON connector_values (connector_id, position)`,
	// By name, not in tools: a tool may be blocked before the first check.
	`CREATE TABLE connector_blocked (
		connector_id INTEGER NOT NULL,
		tool TEXT NOT NULL,
		PRIMARY KEY (connector_id, tool)
	) WITHOUT ROWID`,
	// A row only where a whale's own switch was set.
	`CREATE TABLE connector_switches (
		connector_id INTEGER NOT NULL,
		whale_id INTEGER NOT NULL,
		enabled INTEGER NOT NULL,
		PRIMARY KEY (connector_id, whale_id)
	) WITHOUT ROWID`,
}}, {ID: "connector/0002-tiers", Stmts: []string{
	// A row only where it is not the default, see Tier. By name, not in tools: a
	// tool may be off before the first check.
	`CREATE TABLE connector_tools (
		connector_id INTEGER NOT NULL,
		tool TEXT NOT NULL,
		tier TEXT NOT NULL,
		PRIMARY KEY (connector_id, tool)
	) WITHOUT ROWID`,
	`INSERT INTO connector_tools SELECT connector_id, tool, 'off' FROM connector_blocked`,
	// They were used without asking, which nobody ever chose.
	`INSERT OR IGNORE INTO connector_tools SELECT c.id, t.value ->> 'Name', 'ask'
		FROM connectors c, json_each(c.tools) t WHERE NOT t.value ->> 'ReadOnly'`,
	`DROP TABLE connector_blocked`,
}}, {ID: "connector/0003-aside", Stmts: []string{
	`ALTER TABLE connector_tools ADD COLUMN aside INTEGER NOT NULL DEFAULT 0`,
}}, {ID: "connector/0004-browser", Stmts: []string{
	// What it was started with is no longer kept here.
	`UPDATE connectors SET command = 'browser', args = '[]' WHERE builtin = 'browser'`,
}}, {ID: "connector/0005-sites", Stmts: []string{
	// Opening and leaving pages is not asked about any more. Nobody chose that it
	// was: every tool that is not read-only began so.
	`UPDATE connectors SET tools = (SELECT json_group_array(json(CASE WHEN t.value ->> 'Name' IN (` + quoted(looks) + `)
			THEN json_set(t.value, '$.ReadOnly', json('true')) ELSE t.value END)) FROM json_each(connectors.tools) t)
		WHERE builtin = 'browser' AND tools <> '[]'`,
	`DELETE FROM connector_tools WHERE tier = 'ask' AND tool IN (` + quoted(looks) + `) AND connector_id IN (SELECT id FROM connectors WHERE builtin = 'browser')`,
	`INSERT INTO connector_tools (connector_id, tool, tier) SELECT id, 'browser_drop', 'off' FROM connectors WHERE builtin = 'browser'
		ON CONFLICT DO UPDATE SET tier = 'off', aside = 0`,
}}, {ID: "connector/0006-off", Stmts: []string{
	`ALTER TABLE connectors ADD COLUMN off INTEGER NOT NULL DEFAULT 0`,
	// Nobody having the browser was how it was switched off. It comes back for all.
	`UPDATE connectors SET off = 1, everyone = 1 WHERE builtin = 'browser' AND NOT everyone
		AND NOT EXISTS (SELECT 1 FROM connector_switches WHERE connector_id = connectors.id AND enabled)`,
}}}

// quoted gives names as SQL takes them in a list.
func quoted(names []string) string { return "'" + strings.Join(names, "', '") + "'" }

// Tier is the user's word on what whales may do with a tool. Until there is one
// a tool that the server calls read-only is Direct, and any other Ask.
type Tier string

const (
	Off    Tier = "off"
	Ask    Tier = "ask"    // the user is asked before each call
	Direct Tier = "direct" // called without asking
)

func usual(readOnly bool) Tier {
	if readOnly {
		return Direct
	}
	return Ask
}

// Tool is one tool a server offers.
type Tool struct {
	Name        string // the server's own
	Description string
	// ReadOnly is the server's word that the tool changes nothing.
	ReadOnly bool
	Tier     Tier `json:"-"`
	// Aside says that it was turned off with its group, see SetTiers, and so
	// comes back with it. One turned off alone does not.
	Aside bool `json:"-"`
	// Alone says that it goes with no group: a Builtin has it off, and only
	// its own switch turns it on.
	Alone bool `json:"-"`
}

type Connector struct {
	ID int64
	Definition
	Builtin string // the key of the builtin it was made from
	// Everyone says whether whales without a switch of their own have it.
	Everyone bool
	// Off says that no whale has it, whoever it is for. That stays as it was. Only
	// a builtin is switched off as a whole.
	Off       bool
	Tools     []Tool    // as of the last check
	CheckedAt time.Time // zero when not checked since the last change
	Problem   string    // why the last check failed
	CreatedAt time.Time
	UpdatedAt time.Time

	revision int64
}

// tool gives the one of a name, nil when the last check did not find it.
func (c Connector) tool(name string) *Tool {
	if i := slices.IndexFunc(c.Tools, func(t Tool) bool { return t.Name == name }); i >= 0 {
		return &c.Tools[i]
	}
	return nil
}

// Ready says whether whales can have the connector: it answered as it is now.
func (c Connector) Ready() bool { return !c.CheckedAt.IsZero() && c.Problem == "" }

// New is what a connector is created with.
type New struct {
	Definition Definition
	Everyone   bool
	Blocked    []string // tools that are off from the start
}

// Config is what a Store works with.
type Config struct {
	Now     func() time.Time
	Secrets Secrets
	// Env is the environment programs are started with. Nil means that of this
	// process.
	Env []string
	// CheckLimit is how long a check may take, or to connect, 2 minutes when zero: the first
	// start of a program may have to download it.
	CheckLimit time.Duration
	// HTTP is how a server is reached by URL, http.DefaultTransport when
	// nil.
	HTTP http.RoundTripper
	// Browser is what the builtin of that name runs on. Without one it does not
	// connect.
	Browser Browser
	// Own makes the server of a Builtin that is Own, for a whale, or for a check
	// with 0. The error is what the user gets as its Problem. Nil when there are
	// none.
	Own func(key string, whaleID int64) (*mcp.Server, error)
}

// Store reads and writes the tables of this package.
type Store struct {
	db  *sql.DB
	cfg Config
	// secrets orders the work on the keychain, which can wait for the user
	// and so must not happen inside a transaction.
	secrets sync.Mutex
}

// NewStore takes a database opened with Migrations.
func NewStore(d *sql.DB, cfg Config) *Store {
	if cfg.Env == nil {
		cfg.Env = os.Environ()
	}
	if cfg.CheckLimit == 0 {
		cfg.CheckLimit = 2 * time.Minute
	}
	if cfg.HTTP == nil {
		cfg.HTTP = http.DefaultTransport
	}
	return &Store{db: d, cfg: cfg}
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// write runs f in one transaction. The driver takes the write lock at BEGIN,
// so what f reads cannot change before it writes.
func (s *Store) write(ctx context.Context, f func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// read runs f on one snapshot of the database, without the write lock.
func (s *Store) read(ctx context.Context, f func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	return f(tx)
}

// affectOne turns a statement that changed no row into the error missing.
func affectOne(res sql.Result, err error, missing error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return missing
	}
	return err
}

// stored is a value with the number of its row.
type stored struct {
	id int64
	Value
}

func values(ctx context.Context, q querier, id int64) ([]stored, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, name, value, secret FROM connector_values
		WHERE connector_id = ? ORDER BY position`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []stored
	for rows.Next() {
		var v stored
		if err := rows.Scan(&v.id, &v.Name, &v.Value.Value, &v.Secret); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// setting is a row of connector_tools.
type setting struct {
	tier  Tier
	aside bool
}

func tiersOf(ctx context.Context, q querier, id int64) (map[string]setting, error) {
	rows, err := q.QueryContext(ctx, `SELECT tool, tier, aside FROM connector_tools WHERE connector_id = ?`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]setting{}
	for rows.Next() {
		var tool string
		var x setting
		if err := rows.Scan(&tool, &x.tier, &x.aside); err != nil {
			return nil, err
		}
		out[tool] = x
	}
	return out, rows.Err()
}

func scan(ctx context.Context, q querier, tail string, args ...any) ([]Connector, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, name, title, builtin, transport, command, args, url, everyone, off,
		revision, tools, checked_at, problem, created_at, updated_at FROM connectors `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Connector
	for rows.Next() {
		var c Connector
		var args, tools string
		var checked, created, updated int64
		if err := rows.Scan(&c.ID, &c.Name, &c.Title, &c.Builtin, &c.Transport, &c.Command, &args, &c.URL, &c.Everyone, &c.Off,
			&c.revision, &tools, &checked, &c.Problem, &created, &updated); err != nil {
			return nil, err
		}
		if err := errors.Join(json.Unmarshal([]byte(args), &c.Args), json.Unmarshal([]byte(tools), &c.Tools)); err != nil {
			return nil, err
		}
		if checked != 0 {
			c.CheckedAt = time.UnixMilli(checked)
		}
		c.CreatedAt, c.UpdatedAt = time.UnixMilli(created), time.UnixMilli(updated)
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		c := &out[i]
		vs, err := values(ctx, q, c.ID)
		if err != nil {
			return nil, err
		}
		for _, v := range vs {
			c.Values = append(c.Values, v.Value)
		}
		set, err := tiersOf(ctx, q, c.ID)
		if err != nil {
			return nil, err
		}
		for i := range c.Tools {
			t := &c.Tools[i]
			t.Tier, t.Aside, t.Alone = cmp.Or(set[t.Name].tier, usual(t.ReadOnly)), set[t.Name].aside, alone(c.Builtin, t.Name)
		}
	}
	return out, nil
}

// ofWhale gives those a whale has switched on.
func ofWhale(ctx context.Context, q querier, whaleID int64) ([]Connector, error) {
	return scan(ctx, q, `WHERE NOT off AND coalesce(
		(SELECT enabled FROM connector_switches WHERE connector_id = id AND whale_id = ?), everyone) ORDER BY name`, whaleID)
}

func get(ctx context.Context, q querier, id int64) (Connector, error) {
	cs, err := scan(ctx, q, `WHERE id = ?`, id)
	if err == nil && len(cs) == 0 {
		err = ErrNotFound
	}
	if err != nil {
		return Connector{}, err
	}
	return cs[0], nil
}

// Connector gives one connector. The value of a secret is empty.
func (s *Store) Connector(ctx context.Context, id int64) (c Connector, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		c, err = get(ctx, tx, id)
		return err
	})
	return c, err
}

// List gives every connector by name.
func (s *Store) List(ctx context.Context) (cs []Connector, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		cs, err = scan(ctx, tx, `ORDER BY name`)
		return err
	})
	return cs, err
}

func account(id int64) string { return fmt.Sprintf("connector-value-%d", id) }

// stash puts the new secrets among vs in the keychain and gives the numbers of
// their rows, by position. The rows belong to no connector yet, so whatever
// goes wrong next, Sweep finds them.
func (s *Store) stash(ctx context.Context, vs []Value) (map[int]int64, error) {
	ids := map[int]int64{}
	for i, v := range vs {
		if !v.Secret || v.Value == "" {
			continue
		}
		res, err := s.db.ExecContext(ctx, `INSERT INTO connector_values (connector_id, position, name, value, secret)
			VALUES (0, 0, ?, '', 1)`, v.Name)
		if err != nil {
			return nil, err
		}
		if ids[i], err = res.LastInsertId(); err != nil {
			return nil, err
		}
		if err := s.cfg.Secrets.Set(account(ids[i]), v.Value); err != nil {
			return nil, fmt.Errorf("connector: keep %s in the keychain: %w", v.Name, err)
		}
	}
	return ids, nil
}

// setValues replaces the values of a connector. A secret without a value keeps
// the one of the same name.
func setValues(ctx context.Context, tx *sql.Tx, id int64, vs []Value, stashed map[int]int64) error {
	before, err := values(ctx, tx, id)
	if err != nil {
		return err
	}
	for _, stmt := range []string{
		`DELETE FROM connector_values WHERE connector_id = ? AND secret = 0`,
		`UPDATE connector_values SET connector_id = 0 WHERE connector_id = ?`,
	} {
		if _, err := tx.ExecContext(ctx, stmt, id); err != nil {
			return err
		}
	}
	for i, v := range vs {
		if !v.Secret {
			if _, err := tx.ExecContext(ctx, `INSERT INTO connector_values (connector_id, position, name, value, secret)
				VALUES (?, ?, ?, ?, 0)`, id, i, v.Name, v.Value); err != nil {
				return err
			}
			continue
		}
		row, ok := stashed[i]
		if !ok {
			j := slices.IndexFunc(before, func(b stored) bool { return b.Secret && b.Name == v.Name })
			if j < 0 {
				return fmt.Errorf("%w: %s has no value", ErrSecretNotFound, v.Name)
			}
			row = before[j].id
		}
		res, err := tx.ExecContext(ctx, `UPDATE connector_values SET connector_id = ?, position = ? WHERE id = ?`, id, i, row)
		if err := affectOne(res, err, ErrSecretNotFound); err != nil {
			return err
		}
	}
	return nil
}

func checkFree(ctx context.Context, q querier, name string, self int64) error {
	var n int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM connectors WHERE name = ? AND id <> ?`, name, self).Scan(&n)
	if err == nil && n > 0 {
		return fmt.Errorf("%w: %s", ErrNameTaken, name)
	}
	return err
}

// Create adds a connector. No whale gets it before a check went well. With
// ErrSecretLeft it is there all the same, and for Update likewise: Sweep will
// try the keychain again.
func (s *Store) Create(ctx context.Context, n New) (Connector, error) {
	if n.Definition.Transport == Own {
		return Connector{}, errOwn
	}
	return s.create(ctx, n, "")
}

func (s *Store) create(ctx context.Context, n New, builtin string) (Connector, error) {
	d := n.Definition.clean()
	return s.save(ctx, d, func(tx *sql.Tx, args string, now int64) (int64, error) {
		if err := checkFree(ctx, tx, d.Name, 0); err != nil {
			return 0, err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO connectors
			(name, title, builtin, transport, command, args, url, everyone, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			d.Name, d.Title, builtin, d.Transport, d.Command, args, d.URL, n.Everyone, now, now)
		if err != nil {
			return 0, err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return 0, err
		}
		for _, tool := range n.Blocked {
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO connector_tools (connector_id, tool, tier) VALUES (?, ?, ?)`, id, tool, Off); err != nil {
				return 0, err
			}
		}
		return id, nil
	})
}

// Update replaces the definition. A secret left empty stays as it is. Whales
// lose the connector until the next check.
func (s *Store) Update(ctx context.Context, id int64, d Definition) (Connector, error) {
	d = d.clean()
	if d.Transport == Own {
		return Connector{}, errOwn
	}
	return s.save(ctx, d, func(tx *sql.Tx, args string, now int64) (int64, error) {
		if err := checkFree(ctx, tx, d.Name, id); err != nil {
			return 0, err
		}
		// Another server is not let through on the word given for this one.
		if _, err := tx.ExecContext(ctx, `DELETE FROM connector_tools WHERE tier = ? AND connector_id =
			(SELECT id FROM connectors WHERE id = ? AND (transport, command, args, url) <> (?, ?, ?, ?))`,
			Direct, id, d.Transport, d.Command, args, d.URL); err != nil {
			return 0, err
		}
		res, err := tx.ExecContext(ctx, `UPDATE connectors SET name = ?, title = ?, transport = ?, command = ?, args = ?, url = ?,
			revision = revision + 1, tools = '[]', checked_at = 0, problem = '', updated_at = ? WHERE id = ?`,
			d.Name, d.Title, d.Transport, d.Command, args, d.URL, now, id)
		return id, affectOne(res, err, ErrNotFound)
	})
}

// save checks a definition, puts away its secrets, and has row write it.
func (s *Store) save(ctx context.Context, d Definition, row func(tx *sql.Tx, args string, now int64) (int64, error)) (c Connector, err error) {
	if err := d.Check(); err != nil {
		return Connector{}, err
	}
	args, err := json.Marshal(d.Args)
	if err != nil {
		return Connector{}, err
	}
	s.secrets.Lock()
	defer s.secrets.Unlock()
	stashed, err := s.stash(ctx, d.Values)
	if err == nil {
		err = s.write(ctx, func(tx *sql.Tx) error {
			id, err := row(tx, string(args), s.cfg.Now().UnixMilli())
			if err != nil {
				return err
			}
			if err := setValues(ctx, tx, id, d.Values, stashed); err != nil {
				return err
			}
			c, err = get(ctx, tx, id)
			return err
		})
	}
	// Either the secrets replaced, or the ones just put away in vain.
	swept := s.sweep(ctx)
	if err != nil {
		return Connector{}, err
	}
	return c, swept
}

// Delete removes a connector and its secrets. With ErrSecretLeft it is gone,
// and Sweep will try the keychain again.
func (s *Store) Delete(ctx context.Context, id int64) error {
	s.secrets.Lock()
	defer s.secrets.Unlock()
	err := s.write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM connectors WHERE id = ?`, id)
		if err := affectOne(res, err, ErrNotFound); err != nil {
			return err
		}
		if err := setValues(ctx, tx, id, nil, nil); err != nil {
			return err
		}
		for _, stmt := range []string{
			`DELETE FROM connector_tools WHERE connector_id = ?`,
			`DELETE FROM connector_switches WHERE connector_id = ?`,
		} {
			if _, err := tx.ExecContext(ctx, stmt, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.sweep(ctx)
}

// Sweep takes secrets nothing uses out of the keychain. Call it at start, for
// what a crash or a locked keychain left. The error is an ErrSecretLeft.
func (s *Store) Sweep(ctx context.Context) error {
	s.secrets.Lock()
	defer s.secrets.Unlock()
	return s.sweep(ctx)
}

func (s *Store) sweep(ctx context.Context) error {
	left, err := values(ctx, s.db, 0)
	if err != nil {
		return err
	}
	for _, v := range left {
		if err := s.cfg.Secrets.Delete(account(v.id)); err != nil && !errors.Is(err, ErrSecretNotFound) {
			return fmt.Errorf("%w: %s: %w", ErrSecretLeft, v.Name, err)
		}
		if _, err := s.db.ExecContext(ctx, `DELETE FROM connector_values WHERE id = ?`, v.id); err != nil {
			return err
		}
	}
	return nil
}

func (t Tier) check() error {
	if !slices.Contains([]Tier{Off, Ask, Direct}, t) {
		return fmt.Errorf("connector: no such tier: %q", t)
	}
	return nil
}

func setTier(ctx context.Context, tx *sql.Tx, id int64, tool string, tier Tier, aside bool) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO connector_tools (connector_id, tool, tier, aside) VALUES (?, ?, ?, ?)
		ON CONFLICT (connector_id, tool) DO UPDATE SET tier = excluded.tier, aside = excluded.aside`, id, tool, tier, aside)
	return err
}

// SetTier says what whales may do with a tool the last check found. It holds
// through later checks.
func (s *Store) SetTier(ctx context.Context, id int64, tool string, tier Tier) error {
	if err := tier.check(); err != nil {
		return err
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		c, err := get(ctx, tx, id)
		if err != nil {
			return err
		}
		if c.tool(tool) == nil {
			return fmt.Errorf("%w: %s", ErrNotFound, tool)
		}
		return setTier(ctx, tx, id, tool, tier, false)
	})
}

// ErrAllOff is why a group that is off cannot be Direct in one step, and why
// one with each tool turned off alone cannot come back at all.
var ErrAllOff = errors.New("connector: all the tools of the group are off")

// SetTiers says it of a whole group at once: the tools that call themselves
// read-only, or the others. A tool turned off alone stays off, and one that is
// Alone is not touched. When all of the group is off, those turned off with it
// come back, and only to Ask.
func (s *Store) SetTiers(ctx context.Context, id int64, readOnly bool, tier Tier) error {
	if err := tier.check(); err != nil {
		return err
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		c, err := get(ctx, tx, id)
		if err != nil {
			return err
		}
		var on, aside []Tool
		for _, t := range c.Tools {
			switch {
			case t.Alone || t.ReadOnly != readOnly:
			case t.Tier != Off:
				on = append(on, t)
			case t.Aside:
				aside = append(aside, t)
			}
		}
		if len(on) == 0 && tier != Off {
			if on = aside; len(on) == 0 || tier == Direct {
				return ErrAllOff
			}
		}
		for _, t := range on {
			if err := setTier(ctx, tx, id, t.Name, tier, tier == Off); err != nil {
				return err
			}
		}
		return nil
	})
}

// SetEveryone switches a connector for all whales without a switch of their
// own, those yet to come too.
func (s *Store) SetEveryone(ctx context.Context, id int64, on bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE connectors SET everyone = ? WHERE id = ?`, on, id)
	return affectOne(res, err, ErrNotFound)
}

// SetOff takes a connector from all whales, or gives it back to those it is for.
func (s *Store) SetOff(ctx context.Context, id int64, off bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE connectors SET off = ? WHERE id = ?`, off, id)
	return affectOne(res, err, ErrNotFound)
}

// SetWhale switches a connector for one whale, whatever everyone has.
func (s *Store) SetWhale(ctx context.Context, id, whaleID int64, on bool) error {
	res, err := s.db.ExecContext(ctx, `INSERT INTO connector_switches (connector_id, whale_id, enabled)
		SELECT id, ?, ? FROM connectors WHERE id = ?
		ON CONFLICT (connector_id, whale_id) DO UPDATE SET enabled = excluded.enabled`, whaleID, on, id)
	return affectOne(res, err, ErrNotFound)
}

// ClearWhale takes a whale's own switch away, so that it goes with everyone. One
// without is as good.
func (s *Store) ClearWhale(ctx context.Context, id, whaleID int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if _, err := get(ctx, tx, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM connector_switches WHERE connector_id = ? AND whale_id = ?`, id, whaleID)
		return err
	})
}

// Switches gives the whales with a switch of their own for a connector, and how
// it is set. The others have it when it is for everyone.
func (s *Store) Switches(ctx context.Context, id int64) (map[int64]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT whale_id, enabled FROM connector_switches WHERE connector_id = ?`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var whaleID int64
		var on bool
		if err := rows.Scan(&whaleID, &on); err != nil {
			return nil, err
		}
		out[whaleID] = on
	}
	return out, rows.Err()
}

// DeleteWhale forgets a whale's switches, inside the transaction that removes
// the whale.
func (s *Store) DeleteWhale(ctx context.Context, tx *sql.Tx, whaleID int64) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM connector_switches WHERE whale_id = ?`, whaleID)
	return err
}

// secretsOf reads the secrets of a connector from the keychain, by name.
func (s *Store) secretsOf(vs []stored) (map[string]string, error) {
	s.secrets.Lock()
	defer s.secrets.Unlock()
	out := map[string]string{}
	for _, v := range vs {
		if !v.Secret {
			continue
		}
		secret, err := s.cfg.Secrets.Get(account(v.id))
		if err != nil {
			return nil, fmt.Errorf("connector: read %s from the keychain: %w", v.Name, err)
		}
		out[v.Name] = secret
	}
	return out, nil
}

// tidy cuts a problem down to what fits a notice.
func tidy(s string) string {
	const limit = 1000
	s = strings.ToValidUTF8(strings.TrimSpace(s), "")
	if r := []rune(s); len(r) > limit {
		s = "..." + string(r[len(r)-limit:])
	}
	return s
}
