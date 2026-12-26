package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"mime"
	"os"
	"path/filepath"
	"time"

	"github.com/liustack/mywhale/artifact"
	"github.com/liustack/mywhale/page"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/whale"
)

type (
	// Artifact is a file a whale handed over.
	Artifact = artifact.Artifact
	// ArtifactGroups are the files of a whale by when it handed them over.
	ArtifactGroups = artifact.Groups
	FileState      = artifact.FileState
)

const (
	FilePresent = artifact.FilePresent
	FileMissing = artifact.FileMissing
	FileUnknown = artifact.FileUnknown
)

// File is one file on a card.
type File struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Type   string `json:"type"` // MIME
	Size   int64  `json:"size"`
	TaskID int64  `json:"task_id,omitempty"` // the long task it is from
	// Modified is when it was last changed before it was handed over, zero on
	// the cards of before this was kept.
	Modified time.Time `json:"modified,omitzero"`
	// Width and Height are the size of what is in it as it was handed over, so
	// that the card keeps room for its picture. 0 is not known. Plain says that
	// it was opened and there is nothing to see of it.
	Width  int       `json:"width,omitempty"`
	Height int       `json:"height,omitempty"`
	Plain  bool      `json:"plain,omitempty"`
	File   FileState `json:"-"` // as it is now
}

// Artifacts lists the files a whale handed over.
func (e *Engine) Artifacts(ctx context.Context, whaleID int64) (ArtifactGroups, error) {
	return e.artifacts.List(ctx, whaleID, e.cfg.Location)
}

// SearchArtifacts finds them by a part of their name, the newest first.
func (e *Engine) SearchArtifacts(ctx context.Context, whaleID int64, query string) ([]Artifact, error) {
	return e.artifacts.Search(ctx, whaleID, query)
}

// surveyTime is how long the whale waits for the files of one card to be
// measured. What takes longer goes on the card without a size.
const surveyTime = 5 * time.Second

// Present shows files on a card. The web pages among them are opened first, all
// within pagesTime, and whatever comes of that the card is there.
func (b backend) Present(ctx context.Context, c tools.Caller, d tools.Delivery) ([]tools.PageLook, error) {
	limited, cancel := context.WithTimeout(ctx, pagesTime)
	defer cancel()
	at, err := b.e.locate(ctx, c, "present")
	if err != nil {
		return nil, err
	}
	files := make([]File, len(d.Paths))
	for i, path := range d.Paths {
		info, err := os.Stat(path)
		if err != nil {
			return nil, refuse("There is no file %s that can be read. Nothing was shown. Check the paths and call it again.", path)
		}
		if !info.Mode().IsRegular() {
			return nil, refuse("%s is not a file. Nothing was shown. Give the files themselves.", path)
		}
		switch task.Hollow(path, info.Size()) {
		case task.ReasonEmpty:
			return nil, refuse("%s is empty. Nothing was shown. Make the file again and look at it before you call this.", path)
		case task.ReasonMismatch:
			return nil, refuse("%s is not a real %s file, going by what is in it. Nothing was shown. Make the file again, or give it the extension it should have.", path, filepath.Ext(path))
		case task.ReasonUnreadable:
			return nil, refuse("%s cannot be read. Nothing was shown. Check the file and call it again.", path)
		}
		files[i] = File{Path: path, Name: filepath.Base(path), Type: cmp.Or(mime.TypeByExtension(filepath.Ext(path)), "application/octet-stream"), Size: info.Size(), TaskID: at.task, Modified: info.ModTime()}
	}
	if survey := b.e.cfg.Survey; survey != nil {
		ctx, cancel := context.WithTimeout(limited, surveyTime)
		defer cancel()
		for i := range files {
			f := &files[i]
			var shows bool
			f.Width, f.Height, shows = survey(ctx, f.Path)
			f.Plain = !shows
		}
	}
	var pages []tools.PageLook
	for _, f := range files {
		if !page.Is(f.Path) {
			continue
		}
		l, err := b.e.see(limited, c.WhaleID, f.Path)
		if err != nil {
			return nil, err
		}
		pages = append(pages, pageForWhale(f.Path, l))
	}
	if err := b.e.stillOpen(); err != nil {
		return nil, err
	}
	data, err := json.Marshal(files)
	if err != nil {
		return nil, err
	}
	main, err := b.e.conversation(c.WhaleID)
	if err != nil {
		return nil, err
	}
	return pages, main.call(ctx, func() error {
		id, ok := main.add(whale.NewMessage{Kind: whale.KindFile, Body: d.Note, Data: data})
		if !ok {
			return errors.New("engine: the card of the files could not be saved")
		}
		main.unseen = true
		main.publish()
		for _, f := range files {
			if _, err := b.e.artifacts.Register(b.e.ctx, artifact.New{
				WhaleID: c.WhaleID, TaskID: at.task, MessageID: id, Path: f.Path, Name: f.Name, Type: f.Type, Size: f.Size,
			}); err != nil {
				return err
			}
		}
		b.e.events.emit(Event{Kind: ArtifactsChanged, WhaleID: c.WhaleID})
		return nil
	})
}

func fileState(path string) FileState {
	switch _, err := os.Stat(path); {
	case err == nil:
		return FilePresent
	case errors.Is(err, os.ErrNotExist):
		return FileMissing
	}
	return FileUnknown
}
