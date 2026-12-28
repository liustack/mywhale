package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/tools/toolname"
	"github.com/liustack/mywhale/whale"
)

const trashTool = "trash_put"

// AskTrash is the Ask.Tool of a card about what is to go to the Trash. Ask.Args has
// the paths, without links in them.
var AskTrash = toolname.In(toolname.Kit, trashTool)

// Trash moves files and folders to the Trash for a whale. The tools are outside
// of the sandbox that dsh puts around commands, so what a whale may touch is
// checked here. Of one that asks before every change the user is asked first, as
// about any file it changes. One that cannot be moved keeps no other from it.
func (b backend) Trash(ctx context.Context, c tools.Caller, paths []string) ([]tools.Trashed, error) {
	at, err := b.e.locate(ctx, c, trashTool)
	if err != nil {
		return nil, err
	}
	w, err := b.e.whales.Whale(ctx, c.WhaleID)
	if err != nil {
		return nil, err
	}
	if b.e.cfg.Trash == nil {
		return nil, refuse("There is no Trash to move things to, so nothing was moved. Tell the user. Do not use rm instead.")
	}
	out := make([]tools.Trashed, len(paths))
	asks, agreed := asksFirst(w), make([]string, len(paths))
	if asks {
		if agreed, err = b.e.askForTrash(ctx, at, paths); err != nil {
			return nil, err
		}
	}
	for i, path := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err // stopped, so no more are moved
		}
		out[i] = tools.Trashed{Path: path}
		out[i].As, out[i].Why = b.e.trash(ctx, at, path, asks, agreed[i])
	}
	return out, nil
}

// asksFirst says whether the user is asked before a whale moves anything to the
// Trash, as they are before it changes a file.
func asksFirst(w whale.Whale) bool { return w.Permission == whale.PermissionReadOnly }

// askForTrash asks the user about all that can go to the Trash, on one card, and
// waits for as long as the answer takes. It gives what they said yes to for each
// path, without links in it, "" for one that cannot go and that they were not
// asked about. An error means that nothing may be moved.
func (e *Engine) askForTrash(ctx context.Context, at live, paths []string) (agreed []string, err error) {
	agreed = make([]string, len(paths))
	var show struct {
		Paths []string `json:"paths"`
	}
	for i, path := range paths {
		real, why, err := e.mayTrash(ctx, at.whale, path, true)
		if err != nil {
			return nil, err
		}
		if why != "" {
			continue // trash says so again
		}
		agreed[i] = real
		if !slices.Contains(show.Paths, real) {
			show.Paths = append(show.Paths, real)
		}
	}
	if show.Paths == nil {
		return agreed, nil
	}
	shows, err := json.Marshal(show)
	if err != nil {
		return nil, err
	}
	err = e.gate(ctx, asked{Call: connector.Call{WhaleID: at.whale, Args: tools.Arguments(ctx)}, tool: AskTrash, shows: shows}, false)
	switch {
	case errors.Is(err, errSaidNo):
		return nil, refuse("The user said no, and nothing was moved. Stop there. Do not use rm instead, nor any other way to delete them. Go on without it, or say what you wanted to do.")
	case errors.Is(err, errUnasked):
		return nil, refuse("The user could not be asked about this, so nothing was moved. Do not use rm instead, nor any other way to delete them. Go on without it, or say what you wanted to do.")
	case errors.Is(err, errUnplaced), errors.Is(err, ErrClosed):
		return nil, refuse("%v", err)
	}
	return agreed, err
}

// trash moves one thing, and gives what it is called in the Trash or why it was
// not moved. An error of our own is among the reasons: what was moved before it
// still has to be told. With asked only agreed goes, which the user said yes to,
// "" for nothing. Without it goes by what the whale may write to.
func (e *Engine) trash(ctx context.Context, at live, path string, asked bool, agreed string) (as, why string) {
	real, why, err := e.mayTrash(ctx, at.whale, path, asked)
	if err != nil {
		e.log(fmt.Errorf("engine: may %s go to the Trash: %w", path, err))
		return "", "the app had an error of its own."
	}
	if why != "" {
		return "", why
	}
	if asked && real != agreed {
		return "", "this is not what the user was asked about. It changed in the meantime."
	}
	// Where it was is written down before it goes: the Finder does not always
	// know for things that a program put there.
	id, err := e.store.addTrash(e.ctx, at.whale, at.task, real, e.cfg.Clock.Now())
	if err != nil {
		e.log(fmt.Errorf("engine: record what goes to the Trash: %w", err))
		return "", "the app had an error of its own."
	}
	landed, moveErr := e.cfg.Trash(real)
	// Only the disk is believed. While the application quits, the system says
	// yes and does nothing.
	if !missing(real) {
		if err := e.store.dropTrash(e.ctx, id); err != nil {
			e.log(fmt.Errorf("engine: record what goes to the Trash: %w", err))
		}
		if moveErr != nil {
			return "", fmt.Sprintf("it is still there, as the system would not move it: %s", oneLine(moveErr.Error()))
		}
		return "", "it is still there, the system did not move it."
	}
	if landed == "" || missing(landed) {
		e.log(fmt.Errorf("engine: %s went to the Trash and is not there, in %q: %w", real, landed, cmp.Or(moveErr, errors.New("no error"))))
		return "", "it is gone from there, but it is not in the Trash either as far as the app can see."
	}
	if err := e.store.setTrash(e.ctx, id, landed); err != nil {
		e.log(fmt.Errorf("engine: record what went to the Trash: %w", err))
	}
	return filepath.Base(landed), ""
}

// mayTrash checks whether a whale may move a thing to the Trash. It gives the
// path without links in it, or why not. asked says that the user decides on this
// very thing, so that it may be anywhere.
func (e *Engine) mayTrash(ctx context.Context, whaleID int64, path string, asked bool) (real, why string, err error) {
	path = filepath.Clean(path)
	switch info, err := os.Lstat(path); {
	case errors.Is(err, os.ErrNotExist):
		return "", "there is nothing at this path.", nil
	case err != nil:
		return "", "the app cannot get at it.", nil
	case info.Mode()&os.ModeSymlink != 0:
		return "", "it is a link to something else, and links are not moved.", nil
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", "the app cannot get at it.", nil
	}
	real = filepath.Join(dir, filepath.Base(path))
	ok := asked
	if !ok {
		if ok, err = e.canWrite(ctx, whaleID, real); err != nil {
			return "", "", err
		}
	}
	if !ok {
		return "", "you may not write there. Ask for the folder with folder_request first, and move it once the user has agreed.", nil
	}
	own := []string{e.cfg.Dir, cmp.Or(e.cfg.Records, e.cfg.Dir)}
	for _, o := range own {
		if inside(o, real) || inside(real, o) && !inside(dir, e.whaleDir(whaleID)) {
			return "", "it belongs to this app, which needs it.", nil
		}
	}
	folders, err := e.Folders(ctx)
	if err != nil {
		return "", "", err
	}
	for _, f := range folders {
		if inside(f.Path, real) {
			return "", "it is a folder that whales were let into, or holds one. Only what is in such a folder can be moved.", nil
		}
	}
	return real, "", nil
}

// inside says whether a path is a folder or lies in it, going by what is on the
// disk: a Mac takes upper and lower case in a name for the same.
func inside(path, folder string) bool {
	f, err := os.Stat(folder)
	if err != nil {
		return false
	}
	for ; ; path = filepath.Dir(path) {
		if info, err := os.Stat(path); err == nil && os.SameFile(info, f) {
			return true
		}
		if path == filepath.Dir(path) {
			return false
		}
	}
}

// missing says that there is nothing at a path. When that cannot be told, as of
// the Trash without the leave of the user, there may be.
func missing(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, os.ErrNotExist)
}
