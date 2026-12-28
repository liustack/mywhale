package connector

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
)

// Row is one row in the plugins of a dsh preset. Written as JSON it is what
// dsh reads. A patch of dsh replaces a config whole, so it is all in here.
type Row struct {
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	Config RowConfig `json:"config"`
}

type RowConfig struct {
	ServerName string            `json:"serverName"`
	Transport  string            `json:"transport"`
	URL        string            `json:"url"`
	Headers    map[string]string `json:"headers,omitempty"`
	// StartupTimeoutMs matters: dsh waits this long for a server that does
	// not answer, and every whale waits with it.
	StartupTimeoutMs  int `json:"startupTimeoutMs"`
	ToolCallTimeoutMs int `json:"toolCallTimeoutMs"`
	// ToolLoading is "on-demand" for a connector the model loads the tools of when
	// it needs them, and empty for one whose tools are always in front of it.
	ToolLoading string `json:"toolLoading,omitempty"`
}

// Address is where a whale reaches the Relay, and with which token.
type Address struct{ URL, Token string }

// Set is what one whale gets.
type Set struct {
	// Rows lead to the Relay, for as long as the connectors stay as they are.
	Rows []Row
	// Tools are the names the model will see, for the list of allowed tools
	// and for checking that dsh really has them: it starts all the same when
	// a server does not answer, and does not say so.
	Tools []string
	// Left are the connectors the whale should have and does not get: not
	// checked, or with a Problem.
	Left []Connector
}

// noLimit is about the longest dsh can wait for a call, 24 days. How long a
// tool may take is up to the Relay.
const noLimit = 2_147_000_000

// onDemand is the value of RowConfig.ToolLoading for tools the model loads.
const onDemand = "on-demand"

// ForWhale gives the connectors a whale has switched on, in a steady order.
// One with every tool off has nothing for the whale and is left out.
func (s *Store) ForWhale(ctx context.Context, whaleID int64, at Address) (Set, error) {
	var cs []Connector
	rows := map[int64][]stored{}
	if err := s.read(ctx, func(tx *sql.Tx) (err error) {
		if cs, err = ofWhale(ctx, tx, whaleID); err != nil {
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
		if !slices.ContainsFunc(c.Tools, func(t Tool) bool { return t.Tier != Off }) {
			continue
		}
		// Without its keys it would not work, and dsh could not say why.
		if _, err := s.secretsOf(rows[c.ID]); err != nil {
			c.Problem = err.Error()
			set.Left = append(set.Left, c)
			continue
		}
		row := Row{
			ID: fmt.Sprintf("connector-%d", c.ID), Name: "@deepseek-ai/dsh-mcp-client", Config: RowConfig{
				ServerName: c.Name, Transport: "streamable-http", URL: at.URL + route{whaleID, c.ID, c.revision}.String(),
				Headers:          map[string]string{"Authorization": "Bearer " + at.Token},
				StartupTimeoutMs: 10_000, ToolCallTimeoutMs: noLimit,
			},
		}
		// Every whale has it, and few conversations need it: the full tools would
		// be read with each request. Those of the user are there because they want
		// them, and are fewer.
		if c.Builtin == browserKey {
			row.Config.ToolLoading = onDemand
		}
		set.Rows = append(set.Rows, row)
		for _, t := range c.Tools {
			if t.Tier != Off {
				set.Tools = append(set.Tools, ToolName(c.Name, t.Name))
			}
		}
		if c.Builtin == browserKey {
			set.Tools = append(set.Tools, ToolName(c.Name, HandOver))
		}
	}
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
