package fake

import (
	"os"
	"path/filepath"

	"github.com/liustack/mywhale/app/files"
)

// looks is what was seen of the one web page of the demo.
type looks struct{ w *World }

func (s looks) Look(_ int64, path string) files.Page {
	info, err := os.Stat(path)
	if err != nil || filepath.Base(path) != lantern || info.Size() != int64(len(lanternPage)) {
		return files.Page{}
	}
	return files.Page{Seen: true, Picture: lanternPicture, Size: info.Size(), Modified: info.ModTime()}
}

func (looks) Again(int64, string) {}
func (looks) Missed()             {}
