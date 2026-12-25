package connector

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
)

// Row is one row in the plugins of a dsh preset. Written as JSON it is what
// dsh reads. A patch of dsh replaces a config whole, so it is all in here.
type Row struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Inject makes the row wait for the credentials, without which dsh
	// refuses the templates and with them every session of the preset.
	Inject []string  `json:"inject"`
	Config RowConfig `json:"config"`
}

type RowConfig struct {
	ServerName string            `json:"serverName"`
	Transport  string            `json:"transport"`
	Command    string            `json:"command,omitempty"`
	Args       []string          `json:"args,omitempty"`
	Env        map[string]string `json:"env,omitempty"`
	URL        string            `json:"url,omitempty"`
	Headers    map[string]string `json:"headers,omitempty"`
	// ExpandTemplates has dsh put the secrets in place of their names.
	ExpandTemplates bool `json:"expandTemplates"`
	// StartupTimeoutMs matters: dsh waits this long for a server that does
	// not answer, and every whale waits with it.
	StartupTimeoutMs  int `json:"startupTimeoutMs"`
	ToolCallTimeoutMs int `json:"toolCallTimeoutMs"`
}

// Set is what one whale gets.
type Set struct {
	Rows []Row
	// Env are the secrets the rows name, for the environment of the dsh
	// process and nowhere else. The same connector has the same ones for
	// every whale.
	Env []string
	// Tools are the names the model will see, for the list of allowed tools
	// and for checking that dsh really has them: it starts all the same when
	// a server does not answer, and does not say so.
	Tools []string
	// Left are the connectors the whale should have and does not get: not
	// checked, or with a Problem.
	Left []Connector
}

// ForWhale gives the connectors a whale has switched on, in a steady order.
// One without an allowed tool has nothing for the whale and is left out.
// dir is the folder the connectors may use for this whale.
func (s *Store) ForWhale(ctx context.Context, whaleID int64, dir string) (Set, error) {
	var cs []Connector
	rows := map[int64][]stored{}
	if err := s.read(ctx, func(tx *sql.Tx) (err error) {
		if cs, err = scan(ctx, tx, `WHERE coalesce(
			(SELECT enabled FROM connector_switches WHERE connector_id = id AND whale_id = ?), everyone) ORDER BY name`, whaleID); err != nil {
			return err
		}
		for _, c := range cs {
			if rows[c.ID], err = values(ctx, tx, c.ID); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return Set{}, err
	}
	var set Set
	for _, c := range cs {
		if !c.Ready() {
			set.Left = append(set.Left, c)
			continue
		}
		if !slices.ContainsFunc(c.Tools, func(t Tool) bool { return t.Allowed }) {
			continue
		}
		secrets, err := s.secretsOf(rows[c.ID])
		if err != nil {
			c.Problem = err.Error()
			set.Left = append(set.Left, c)
			continue
		}
		vs := map[string]string{}
		for _, v := range rows[c.ID] {
			vs[v.Name] = v.Value.Value
			if v.Secret {
				ref := fmt.Sprintf("MYWHALE_SECRET_%d", v.id)
				vs[v.Name] = "${credential:" + ref + "}"
				set.Env = append(set.Env, ref+"="+secrets[v.Name])
			}
		}
		cfg := RowConfig{ServerName: c.Name, ExpandTemplates: true, StartupTimeoutMs: 10_000, ToolCallTimeoutMs: 120_000}
		if c.Transport == Stdio {
			cfg.Transport, cfg.Command, cfg.Args, cfg.Env = "stdio", c.Command, inDir(c.Args, filepath.Join(dir, c.Name)), vs
		} else {
			cfg.Transport, cfg.URL, cfg.Headers = "streamable-http", c.URL, vs
		}
		set.Rows = append(set.Rows, Row{
			ID: fmt.Sprintf("connector-%d", c.ID), Name: "@deepseek-ai/dsh-mcp-client", Inject: []string{"credentials"}, Config: cfg,
		})
		for _, t := range c.Tools {
			if t.Allowed {
				set.Tools = append(set.Tools, ToolName(c.Name, t.Name))
			}
		}
	}
	slices.Sort(set.Env)
	slices.Sort(set.Tools)
	return set, nil
}

var unnamable = regexp.MustCompile(`[^A-Za-z0-9_-]`)

// ToolName is what the model sees a tool of a server as. It follows
// publicToolName of dsh, which gives a name that does not fit a new one.
func ToolName(server, tool string) string {
	const limit, digits = 64, 12
	raw := "mcp__" + server + "__" + tool
	// dsh counts in UTF-16, where a character outside the basic plane is
	// two, and puts a _ in place of each.
	var name string
	for _, r := range raw {
		switch {
		case r > 0xFFFF:
			name += "__"
		case unnamable.MatchString(string(r)):
			name += "_"
		default:
			name += string(r)
		}
	}
	if name == raw && len(name) <= limit {
		return name
	}
	sum := sha256.Sum256([]byte(server + "\x00" + tool))
	return name[:min(len(name), limit-digits-1)] + "_" + hex.EncodeToString(sum[:])[:digits]
}
