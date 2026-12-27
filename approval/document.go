package approval

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
)

// papers are the sorts of files that nothing runs. A web page is none of them.
var papers = []string{".md", ".txt", ".csv", ".tsv"}

// Document gives the path of the one document a call of a tool writes, when that
// is certainly all it does. The rest gives false, and so does whatever is not
// known, as with Loss: an action that is not known to lose anything is not
// known to be harmless.
//
// Whether something is at the path already is not looked at. Writing there takes
// away what it holds.
func Document(tool string, args json.RawMessage) (path string, ok bool) {
	if tool != "write" {
		return "", false
	}
	if _, err := Fingerprint(tool, args); err != nil {
		return "", false // could be read in two ways
	}
	var a map[string]any
	if json.Unmarshal(args, &a) != nil {
		return "", false
	}
	for k, v := range a {
		switch _, text := v.(string); k {
		case "file_path", "content":
			if !text {
				return "", false
			}
		case "description", "justification", "sandbox_permissions": // say why, and change nothing
		default:
			return "", false
		}
	}
	path, _ = a["file_path"].(string)
	if _, ok := a["content"]; !ok || !filepath.IsAbs(path) {
		return "", false
	}
	path = filepath.Clean(path)
	if !slices.Contains(papers, strings.ToLower(filepath.Ext(path))) || !Plain(path) {
		return "", false
	}
	return path, true
}

// Plain says that a path leads through no hidden folder and no Library, which is
// where programs keep what sets them up.
func Plain(path string) bool {
	return !slices.ContainsFunc(strings.Split(path, string(filepath.Separator)), func(part string) bool {
		return strings.HasPrefix(part, ".") || strings.EqualFold(part, "Library")
	})
}
