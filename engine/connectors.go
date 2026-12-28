package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/tools/toolname"
	"github.com/liustack/mywhale/whale"
)

type (
	// ConnectorDefinition says how a tool server from outside is reached. The
	// value of a secret can only be written: read back it is empty.
	ConnectorDefinition = connector.Definition
	ConnectorValue      = connector.Value
	// NewConnector is what a connector is made from.
	NewConnector  = connector.New
	ConnectorTool = connector.Tool
	// ToolTier says what whales may do with one.
	ToolTier = connector.Tier
)

const (
	ToolOff    = connector.Off
	ToolAsk    = connector.Ask // the user is asked before each call
	ToolDirect = connector.Direct
)

// Connector is a tool server from outside, for the whales it is switched on
// for.
type Connector struct {
	connector.Connector
	// Trying: it is being tried right now. The first time can take minutes, as a
	// program may have to be downloaded.
	Trying bool
}

// ConnectorState is how a whale stands to a connector.
type ConnectorState string

const (
	ConnectorOff ConnectorState = "off"
	// ConnectorUntried: it is on, and no whale gets it before it was tried.
	ConnectorUntried ConnectorState = "untried"
	// ConnectorLeftOut: it is on, and the whale does not get it, for Reason.
	ConnectorLeftOut ConnectorState = "left_out"
	// ConnectorEmpty: it is on, and each of its tools is switched off.
	ConnectorEmpty ConnectorState = "empty"
	// ConnectorWaiting: dsh has not been set up with it as it is now, or has not
	// said yet whether it came up. That shows with the first message.
	ConnectorWaiting ConnectorState = "waiting"
	ConnectorReady   ConnectorState = "ready"   // the whale has all of Tools
	ConnectorPartly  ConnectorState = "partly"  // the whale does without Missing
	ConnectorMissed  ConnectorState = "missing" // dsh did not get it up, Reason says why if that is known
)

// WhaleConnector is one connector as one whale has it.
type WhaleConnector struct {
	Connector Connector
	Own       bool // it has a switch of its own, else it goes with everyone
	State     ConnectorState
	Reason    string
	// Tools are the ones the whale has at this moment, as dsh said, by the names
	// of the server. One that was switched off is among them until dsh is set up
	// anew, for which the whales have to be at rest.
	Tools   []string
	Missing []string // those it should have and has not
}

// plugs is what is known of the connectors of the running dsh.
type plugs struct {
	mu      sync.Mutex
	heard   map[int64]bool               // whales dsh told us about since it came up
	missing map[int64][]MissingConnector // what they do without
	left    map[int64][]connector.Connector
	asked   map[string]bool // connectors that were tried for the reason, since dsh came up
	trying  map[int64]int   // connectors being tried
}

func (e *Engine) connectorDir(whaleID int64) string {
	return filepath.Join(e.cfg.Dir, "connectors", fmt.Sprint(whaleID))
}

// plugIn puts the connectors of a whale into the setup.
func (e *Engine) plugIn(ctx context.Context, p *Preset) error {
	at := connector.Address{URL: strings.TrimSuffix(p.ToolsURL, "/mcp"), Token: p.ToolsToken}
	set, err := e.connectors.ForWhale(ctx, p.whale, at)
	if err != nil {
		return err
	}
	p.Connectors, p.ConnectorTools = set.Rows, set.Tools
	e.plugs.mu.Lock()
	if e.plugs.left == nil {
		e.plugs.left = map[int64][]connector.Connector{}
	}
	e.plugs.left[p.whale] = set.Left
	e.plugs.mu.Unlock()
	e.reportConnectors(p.whale)
	return nil
}

// unplug forgets a deleted whale.
func (e *Engine) unplug(whaleID int64) {
	e.plugs.mu.Lock()
	defer e.plugs.mu.Unlock()
	delete(e.plugs.heard, whaleID)
	delete(e.plugs.missing, whaleID)
	delete(e.plugs.left, whaleID)
}

// sweepFolders removes what whales that are gone left with their skills and
// connectors, such as a browser that is signed in. That is only possible once
// the dsh that had them is gone too. The folders whales work in stay.
func (e *Engine) sweepFolders(s Setup) {
	for _, kind := range []string{"skills", "connectors"} {
		root := filepath.Join(e.cfg.Dir, kind)
		entries, err := os.ReadDir(root)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			e.log(fmt.Errorf("engine: %w", err))
		}
		for _, d := range entries {
			id, err := strconv.ParseInt(d.Name(), 10, 64)
			if err != nil || slices.ContainsFunc(s.Presets, func(p Preset) bool { return p.whale == id }) {
				continue
			}
			// One made since the setup was read is there all the same.
			if _, err := e.whales.Whale(e.ctx, id); !errors.Is(err, whale.ErrWhaleNotFound) {
				continue
			}
			if err := os.RemoveAll(filepath.Join(root, d.Name())); err != nil {
				e.log(fmt.Errorf("engine: %w", err))
			}
		}
	}
}

// connectorsForgotten is for a dsh that has just come up and has said nothing
// yet.
func (e *Engine) connectorsForgotten() {
	e.plugs.mu.Lock()
	e.plugs.asked = map[string]bool{}
	clear(e.plugs.heard)
	clear(e.plugs.missing)
	e.plugs.mu.Unlock()
	for _, c := range e.pod() {
		e.reportConnectors(c.whale)
	}
	e.events.emit(Event{Kind: ConnectorsChanged})
}

// connectorsChecked takes in which connectors a whale does without. dsh does
// not say why, so those are tried once.
func (e *Engine) connectorsChecked(whaleID int64, missing []MissingConnector) {
	e.plugs.mu.Lock()
	e.plugs.heard[whaleID], e.plugs.missing[whaleID] = true, missing
	var names []string
	for _, m := range missing {
		if m.Gone && !e.plugs.asked[m.Name] {
			e.plugs.asked[m.Name] = true
			names = append(names, m.Name)
		}
	}
	e.plugs.mu.Unlock()
	e.reportConnectors(whaleID)
	e.events.emit(Event{Kind: ConnectorsChanged, WhaleID: whaleID})
	if len(names) == 0 {
		return
	}
	e.spawn(func() {
		all, err := e.connectors.List(e.ctx)
		if err != nil {
			e.log(fmt.Errorf("engine: connectors: %w", err))
			return
		}
		for _, c := range all {
			if slices.Contains(names, c.Name) {
				e.tryConnector(e.ctx, c.ID)
			}
		}
		e.reportConnectors(whaleID)
	})
}

// reportConnectors says in Health what a whale should have and has not.
func (e *Engine) reportConnectors(whaleID int64) {
	e.plugs.mu.Lock()
	var names []string
	for _, c := range e.plugs.left[whaleID] {
		// Nobody chose the browser, so that there is none to run it on is no trouble
		// until a whale needs it, which then tells the user.
		if c.Problem != "" && c.Problem != NoChrome {
			names = append(names, c.Name)
		}
	}
	for _, m := range e.plugs.missing[whaleID] {
		names = append(names, m.Name)
	}
	e.plugs.mu.Unlock()
	slices.Sort(names)
	if names = slices.Compact(names); len(names) > 0 {
		e.health.report(ConnectorMissing, whaleID, strings.Join(names, ", "))
	} else {
		e.health.clear(whaleID, ConnectorMissing)
	}
}

// tryConnector tries one and keeps what comes of it. The error is only for a
// try that could not be made.
func (e *Engine) tryConnector(ctx context.Context, id int64) (Connector, error) {
	count := func(by int) {
		e.plugs.mu.Lock()
		e.plugs.trying[id] += by
		e.plugs.mu.Unlock()
		e.events.emit(Event{Kind: ConnectorsChanged})
	}
	count(1)
	c, err := e.connectors.Check(ctx, id)
	count(-1)
	if err != nil && !errors.Is(err, connector.ErrNotFound) && !errors.Is(err, connector.ErrChanged) && e.ctx.Err() == nil {
		e.log(fmt.Errorf("engine: try connector %d: %w", id, err))
	}
	return e.viewConnector(c), err
}

func (e *Engine) viewConnector(c connector.Connector) Connector {
	e.plugs.mu.Lock()
	defer e.plugs.mu.Unlock()
	return Connector{Connector: c, Trying: e.plugs.trying[c.ID] > 0}
}

// tryLater tries one behind, and gives it to the whales when it works.
func (e *Engine) tryLater(id int64) {
	e.spawn(func() {
		if _, err := e.tryConnector(e.ctx, id); err == nil {
			e.logSetup(e.pluggedAnew())
		}
	})
}

func (e *Engine) logSetup(err error) {
	if err != nil && e.ctx.Err() == nil {
		e.log(fmt.Errorf("engine: connectors: %w", err))
	}
}

// pluggedAnew has dsh set up again if it lacks a connector that works, or if
// the setup is another one by now. That waits until all whales are at rest.
func (e *Engine) pluggedAnew() error {
	all, err := e.connectors.List(e.ctx)
	if err != nil {
		return err
	}
	e.plugs.mu.Lock()
	lacking := false
	for _, ms := range e.plugs.missing {
		for _, m := range ms {
			lacking = lacking || slices.ContainsFunc(all, func(c connector.Connector) bool { return c.Name == m.Name && c.Ready() })
		}
	}
	e.plugs.mu.Unlock()
	if lacking {
		e.keeper.mu.Lock()
		e.keeper.force = true
		e.keeper.mu.Unlock()
	}
	return e.keeper.changed(e.ctx)
}

// tryMissing tries whatever a whale should have and has not, and goes on with
// what works.
func (e *Engine) tryMissing() {
	all, err := e.connectors.List(e.ctx)
	if err != nil {
		e.logSetup(err)
		return
	}
	names := map[string]bool{}
	e.plugs.mu.Lock()
	for _, ms := range e.plugs.missing {
		for _, m := range ms {
			names[m.Name] = true
		}
	}
	for _, cs := range e.plugs.left {
		for _, c := range cs {
			names[c.Name] = true
		}
	}
	e.plugs.mu.Unlock()
	for _, c := range all {
		if names[c.Name] {
			e.tryConnector(e.ctx, c.ID)
		}
	}
	e.logSetup(e.pluggedAnew())
}

// Connectors lists them by name.
func (e *Engine) Connectors(ctx context.Context) ([]Connector, error) {
	all, err := e.connectors.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Connector, len(all))
	for i, c := range all {
		out[i] = e.viewConnector(c)
	}
	return out, nil
}

// Connector gives one.
func (e *Engine) Connector(ctx context.Context, id int64) (Connector, error) {
	c, err := e.connectors.Connector(ctx, id)
	return e.viewConnector(c), err
}

// changeConnectors does something to the connectors and brings dsh up to it.
// ErrSecretLeft is given back though all was done.
func (e *Engine) changeConnectors(f func() error) error {
	if !e.isOpen() {
		return ErrClosed
	}
	done := f()
	if done != nil && !errors.Is(done, connector.ErrSecretLeft) {
		return done
	}
	e.events.emit(Event{Kind: ConnectorsChanged})
	return cmp.Or(e.keeper.changed(e.ctx), done)
}

// AddConnector makes a connector and tries it behind. No whale gets it before
// it was tried and works.
func (e *Engine) AddConnector(ctx context.Context, n NewConnector) (Connector, error) {
	var c connector.Connector
	err := e.changeConnectors(func() (err error) {
		c, err = e.connectors.Create(ctx, n)
		return err
	})
	if c.ID != 0 {
		e.tryLater(c.ID)
	}
	return e.viewConnector(c), err
}

// UpdateConnector changes how one is reached. A secret left empty stays. Whales
// lose it until it has been tried again, which happens behind.
func (e *Engine) UpdateConnector(ctx context.Context, id int64, d ConnectorDefinition) (Connector, error) {
	var c connector.Connector
	err := e.changeConnectors(func() (err error) {
		c, err = e.connectors.Update(ctx, id, d)
		return err
	})
	if c.ID != 0 {
		e.tryLater(c.ID)
	}
	return e.viewConnector(c), err
}

// DeleteConnector removes one with its keys. Whales lose it once dsh is set up
// anew.
func (e *Engine) DeleteConnector(ctx context.Context, id int64) error {
	return e.changeConnectors(func() error { return e.connectors.Delete(ctx, id) })
}

// TryConnector tries one now and gives back what came of it: its tools, or a
// Problem. It calls no tool and costs nothing. When it works, whales that did
// without get it.
func (e *Engine) TryConnector(ctx context.Context, id int64) (Connector, error) {
	if !e.isOpen() {
		return Connector{}, ErrClosed
	}
	c, err := e.tryConnector(ctx, id)
	if err != nil {
		return c, err
	}
	return c, e.pluggedAnew()
}

// SetConnectorTool says what whales may do with a single tool of it. That
// counts from the next call on, though a whale may still see a tool that is off
// until dsh is set up anew.
func (e *Engine) SetConnectorTool(ctx context.Context, id int64, tool string, to ToolTier) error {
	return e.changeConnectors(func() error { return e.connectors.SetTier(ctx, id, tool, to) })
}

// SetConnectorTools says it of all its tools that call themselves read-only, or
// of all the others, see connector.Store.SetTiers.
func (e *Engine) SetConnectorTools(ctx context.Context, id int64, readOnly bool, to ToolTier) error {
	return e.changeConnectors(func() error { return e.connectors.SetTiers(ctx, id, readOnly, to) })
}

// SetConnectorForEveryone switches one for all whales without a switch of their
// own, those yet to come too.
func (e *Engine) SetConnectorForEveryone(ctx context.Context, id int64, on bool) error {
	return e.changeConnectors(func() error { return e.connectors.SetEveryone(ctx, id, on) })
}

// SetConnectorForWhale switches one for one whale, whatever everyone has.
func (e *Engine) SetConnectorForWhale(ctx context.Context, id, whaleID int64, on bool) error {
	if _, err := e.whales.Whale(ctx, whaleID); err != nil {
		return err
	}
	return e.changeConnectors(func() error { return e.connectors.SetWhale(ctx, id, whaleID, on) })
}

// ConnectorFollowsEveryone takes away the switch a whale has of its own for one.
func (e *Engine) ConnectorFollowsEveryone(ctx context.Context, id, whaleID int64) error {
	if _, err := e.whales.Whale(ctx, whaleID); err != nil {
		return err
	}
	return e.changeConnectors(func() error { return e.connectors.ClearWhale(ctx, id, whaleID) })
}

const browser = toolname.Browser

// browserFirst is how long dsh waits for the first try of the browser, which took two
// and a half seconds when measured. Without that the first message would go to a whale
// that does not have the browser yet.
const browserFirst = 5 * time.Second

// haveBrowser has the browser there from the start. With nothing on record of it the
// user has never turned its switch: one they turned off stays on record. It gives the
// one that has to be tried before whales get it, 0 for none.
func (e *Engine) haveBrowser(ctx context.Context) (untried int64, err error) {
	if e.cfg.Browser == nil {
		return 0, nil
	}
	all, err := e.connectors.List(ctx)
	if err != nil {
		return 0, err
	}
	i := slices.IndexFunc(all, func(c connector.Connector) bool { return c.Builtin == browser })
	if i < 0 {
		c, err := e.connectors.AddBuiltin(ctx, browser, true)
		switch {
		case errors.Is(err, connector.ErrNameTaken): // the user has one of their own by that name
			return 0, nil
		case err != nil && !errors.Is(err, connector.ErrSecretLeft):
			return 0, err
		}
		return c.ID, nil
	}
	if all[i].Off || all[i].Ready() {
		return 0, nil
	}
	return all[i].ID, nil
}

// afterFirstTry tries a connector and then calls f, or before it is done when that
// takes too long. Whales get it either way once it works.
func (e *Engine) afterFirstTry(id int64, f func()) {
	tried := make(chan struct{})
	e.spawn(func() {
		_, err := e.tryConnector(e.ctx, id)
		close(tried)
		if err == nil {
			e.logSetup(e.pluggedAnew())
		}
	})
	e.spawn(func() {
		limited, cancel := e.timeout(browserFirst)
		defer cancel()
		select {
		case <-tried:
		case <-limited.Done():
		}
		f()
	})
}

// SetBrowser lets whales use the browser, or no longer. It is on until the user says
// otherwise, see haveBrowser. Who may is apart from that and stays: all whales, those
// yet to come too, until SetConnectorForEveryone or SetConnectorForWhale says
// otherwise. It is the Google Chrome or Microsoft Edge of this computer with a profile
// all whales share, which stays signed in where the user signed in. It is tried
// behind, and what is missing for it is its Problem, NoChrome above all.
func (e *Engine) SetBrowser(ctx context.Context, on bool) (Connector, error) {
	c, err := e.setBuiltin(ctx, browser, on)
	if err == nil && on && !c.Ready() {
		e.tryLater(c.ID)
	}
	return e.viewConnector(c), err
}

// setBuiltin switches a builtin on or off, whoever it is for. It is there from the
// first time on, for every whale, and its zero value stands for never.
func (e *Engine) setBuiltin(ctx context.Context, key string, on bool) (c connector.Connector, err error) {
	err = e.changeConnectors(func() error {
		all, err := e.connectors.List(ctx)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(all, func(c connector.Connector) bool { return c.Builtin == key })
		switch {
		case i >= 0:
			c = all[i]
			c.Off = !on
			return e.connectors.SetOff(ctx, c.ID, !on)
		case on:
			c, err = e.connectors.AddBuiltin(ctx, key, true)
		}
		return err
	})
	return c, err
}

// given says whether a whale is among those a connector is for.
func (e *Engine) given(ctx context.Context, id int64, everyone bool, whaleID int64) (bool, error) {
	own, err := e.connectors.Switches(ctx, id)
	on, set := own[whaleID]
	return on || !set && everyone, err
}

// NoChrome is the Problem of the browser without Google Chrome.
const NoChrome = connector.NoChrome

// serverName gives a tool by the name of the server. One that the last try did
// not find goes by what the model calls it.
func (c Connector) serverName(tool string) string {
	for _, t := range c.Tools {
		if connector.ToolName(c.Name, t.Name) == tool {
			return t.Name
		}
	}
	return strings.TrimPrefix(tool, connector.ToolName(c.Name, ""))
}

// WhaleConnectors says how a whale stands to each connector.
func (e *Engine) WhaleConnectors(ctx context.Context, whaleID int64) ([]WhaleConnector, error) {
	if _, err := e.whales.Whale(ctx, whaleID); err != nil {
		return nil, err
	}
	all, err := e.Connectors(ctx)
	if err != nil {
		return nil, err
	}
	wanted, running := e.keeper.presets(whaleID)
	e.plugs.mu.Lock()
	heard := e.plugs.heard[whaleID]
	missing := slices.Clone(e.plugs.missing[whaleID])
	left := slices.Clone(e.plugs.left[whaleID])
	e.plugs.mu.Unlock()
	out := make([]WhaleConnector, len(all))
	for i, c := range all {
		switches, err := e.connectors.Switches(ctx, c.ID)
		if err != nil {
			return nil, err
		}
		on, own := switches[whaleID]
		x := WhaleConnector{Connector: c, Own: own, State: ConnectorWaiting}
		var lost MissingConnector
		if m := slices.IndexFunc(missing, func(m MissingConnector) bool { return m.Name == c.Name }); m >= 0 {
			lost = missing[m]
		}
		if heard {
			for _, tool := range running.toolsOf(c.Name) {
				if name := c.serverName(tool); slices.Contains(lost.Tools, tool) {
					x.Missing = append(x.Missing, name)
				} else {
					x.Tools = append(x.Tools, name)
				}
			}
		}
		l := slices.IndexFunc(left, func(l connector.Connector) bool { return l.ID == c.ID })
		switch {
		case c.Off, own && !on, !own && !c.Everyone:
			x.State = ConnectorOff
		case c.Problem != "" && lost.Name == "":
			x.State, x.Reason = ConnectorLeftOut, c.Problem
		case c.Problem == "" && !c.Ready():
			x.State = ConnectorUntried
		case l >= 0 && left[l].Problem != "":
			x.State, x.Reason = ConnectorLeftOut, left[l].Problem
		case c.Ready() && !slices.ContainsFunc(c.Tools, func(t ConnectorTool) bool { return t.Tier != ToolOff }):
			x.State = ConnectorEmpty
		case !heard || !sameConnector(wanted, running, c.Name):
		case lost.Gone:
			x.State, x.Reason = ConnectorMissed, c.Problem
		case len(lost.Tools) > 0:
			x.State = ConnectorPartly
		default:
			x.State = ConnectorReady
		}
		out[i] = x
	}
	return out, nil
}
