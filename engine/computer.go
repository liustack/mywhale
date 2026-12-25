package engine

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

const (
	settingComputer = "computer"
	oldestMacOS     = 14
)

// ErrOldSystem refuses to have the computer controlled where dsh cannot.
var ErrOldSystem = errors.New("engine: controlling the computer takes a newer macOS")

// ComputerUse is what there is to know before a whale is let at the computer.
// It clicks, types and looks in the user's own applications.
type ComputerUse struct {
	On bool
	// Pending: dsh has not been set up accordingly yet. It is once all whales are
	// at rest.
	Pending bool
	// Supported: the system is new enough. Needs is the oldest that is.
	Supported bool
	Needs     string
	// Helper is the program of dsh that does it. macOS has to give the
	// Permissions to this one and not to mywhale, in System Settings, Privacy &
	// Security. Whether it has them only shows when the whale tries: the tool
	// then fails and tells the whale, and dsh opens nothing by itself.
	Helper      string
	Permissions []ComputerPermission
	// AsksPerApp: before the first use of each application the whale's chat asks
	// the user, for as long as it takes. A yes can be kept for later.
	AsksPerApp bool
	// RunsCode: what the whale does there is code it writes. Within an allowed
	// application the single steps are not asked about.
	RunsCode bool
}

// ComputerPermission is a permission of macOS.
type ComputerPermission string

const (
	Accessibility   ComputerPermission = "accessibility"
	ScreenRecording ComputerPermission = "screen_recording"
)

// Computer tells about a whale and the computer.
func (e *Engine) Computer(ctx context.Context, whaleID int64) (ComputerUse, error) {
	out := ComputerUse{
		Supported: atLeast(e.cfg.MacOS, oldestMacOS), Needs: strconv.Itoa(oldestMacOS), Helper: "DSH Computer Use.app",
		Permissions: []ComputerPermission{Accessibility, ScreenRecording}, AsksPerApp: true, RunsCode: true,
	}
	if _, err := e.whales.Whale(ctx, whaleID); err != nil {
		return out, err
	}
	ids, err := e.computers(ctx)
	if err != nil {
		return out, err
	}
	out.On = slices.Contains(ids, whaleID)
	_, running := e.keeper.presets(whaleID)
	out.Pending = running.Computer != out.On
	return out, nil
}

// SetComputer lets a whale control the computer, or no longer. It is off unless
// the user says so.
func (e *Engine) SetComputer(ctx context.Context, whaleID int64, on bool) error {
	if _, err := e.whales.Whale(ctx, whaleID); err != nil {
		return err
	}
	if on && !atLeast(e.cfg.MacOS, oldestMacOS) {
		return ErrOldSystem
	}
	e.settingMu.Lock()
	ids, err := e.computers(ctx)
	if err == nil {
		ids = slices.DeleteFunc(ids, func(id int64) bool { return id == whaleID })
		if on {
			ids = append(ids, whaleID)
		}
		err = e.store.set(ctx, settingComputer, ids)
	}
	e.settingMu.Unlock()
	if err != nil {
		return err
	}
	return e.whalesChanged(ctx)
}

// computers gives the whales that may control the computer.
func (e *Engine) computers(ctx context.Context) (ids []int64, err error) {
	return ids, e.store.setting(ctx, settingComputer, &ids)
}

func systemVersion() string {
	v, err := syscall.Sysctl("kern.osproductversion")
	if err != nil {
		return ""
	}
	return v
}

func atLeast(version string, major int) bool {
	first, _, _ := strings.Cut(version, ".")
	n, err := strconv.Atoi(first)
	return err == nil && n >= major
}
