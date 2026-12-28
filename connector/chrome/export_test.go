//go:build browser

package chrome

import (
	"context"
	"encoding/json"
)

// Minimize puts the window with the tab of a whale away.
func (b *Browser) Minimize(ctx context.Context, whaleID int64) error {
	h, at := b.hub, map[string]any{"targetId": b.hub.of(whaleID)[0]}
	var w struct{ WindowID int64 }
	if err := h.do(ctx, "", "Browser.getWindowForTarget", at, &w); err != nil {
		return err
	}
	return h.do(ctx, "", "Browser.setWindowBounds", map[string]any{"windowId": w.WindowID, "bounds": map[string]string{"windowState": "minimized"}}, nil)
}

// Window is how Chrome says the window with the tab of a whale stands, such as
// "minimized".
func (b *Browser) Window(ctx context.Context, whaleID int64) (string, error) {
	var w struct{ Bounds struct{ WindowState string } }
	err := b.hub.do(ctx, "", "Browser.getWindowForTarget", map[string]any{"targetId": b.hub.of(whaleID)[0]}, &w)
	return w.Bounds.WindowState, err
}

// Ask runs a script in the tab of a whale and gives what it says, as JSON.
func (b *Browser) Ask(ctx context.Context, whaleID int64, script string) (string, error) {
	h := b.hub
	session, err := h.visit(ctx, h.of(whaleID)[0])
	if err != nil {
		return "", err
	}
	defer h.quit(session)
	var got struct {
		Result struct{ Value json.RawMessage }
	}
	err = h.do(ctx, session, "Runtime.evaluate", map[string]any{"expression": script, "returnByValue": true}, &got)
	return string(got.Result.Value), err
}
