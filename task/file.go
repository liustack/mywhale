package task

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// headSize is how much of a file is read. Readers look for the mark of a PDF
// in as much, as some programs put something before it.
const headSize = 1024

var zipped = []string{"PK\x03\x04"}

// magic is what files of the kinds that can be told for sure begin with.
var magic = map[string][]string{
	".png":  {"\x89PNG\r\n\x1a\n"},
	".jpg":  {"\xff\xd8\xff"},
	".jpeg": {"\xff\xd8\xff"},
	".gif":  {"GIF87a", "GIF89a"},
	".docx": zipped,
	".xlsx": zipped,
	".pptx": zipped,
}

// Hollow says why a file of this size holds nothing to show for: ReasonEmpty,
// ReasonMismatch when it is not what its extension says, or ReasonUnreadable.
// It is "" for all others, also for those of a kind it does not know.
func Hollow(path string, size int64) Reason {
	if size == 0 {
		return ReasonEmpty
	}
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".pdf" && magic[ext] == nil {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ReasonUnreadable
	}
	defer f.Close()
	head, err := io.ReadAll(io.LimitReader(f, headSize))
	if err != nil {
		return ReasonUnreadable
	}
	if ext == ".pdf" && bytes.Contains(head, []byte("%PDF-")) {
		return ""
	}
	for _, m := range magic[ext] {
		if bytes.HasPrefix(head, []byte(m)) {
			return ""
		}
	}
	return ReasonMismatch
}
