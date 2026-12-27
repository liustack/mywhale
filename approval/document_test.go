package approval_test

import (
	"encoding/json"
	"testing"

	"github.com/liustack/mywhale/approval"
)

// Only a call that does nothing but write one whole document is told apart.
// Everything else gives no path, commands above all: what is not known to lose
// anything is not known to be harmless either.
func TestOnlyAWholeDocumentIsOne(t *testing.T) {
	for args, want := range map[string]string{
		`{"file_path":"/Users/a/报告.md","content":"一"}`:                                                                 "/Users/a/报告.md",
		`{"file_path":"/Users/a/x/../b.CSV","content":""}`:                                                             "/Users/a/b.CSV",
		`{"file_path":"/Users/a/b.txt","content":"一","description":"写","justification":"要","sandbox_permissions":"r"}`: "/Users/a/b.txt",

		`{"file_path":"b.md","content":"一"}`:                                   "", // from where is not told
		`{"file_path":"/Users/a/b.sh","content":"一"}`:                          "", // runs
		`{"file_path":"/Users/a/b.html","content":"一"}`:                        "", // so does this
		`{"file_path":"/Users/a/Makefile","content":"一"}`:                      "",
		`{"file_path":"/Users/a/.md","content":"一"}`:                           "",
		`{"file_path":"/Users/a/.config/b.txt","content":"一"}`:                 "", // programs are set up there
		`{"file_path":"/Users/a/Library/b.txt","content":"一"}`:                 "",
		`{"file_path":"/Users/a/library/b.txt","content":"一"}`:                 "",
		`{"file_path":"/Users/a/b.md"}`:                                        "",
		`{"file_path":"/Users/a/b.md","content":1}`:                            "",
		`{"file_path":"/Users/a/b.md","content":"一","then":"rm"}`:              "", // something not known
		`{"File_Path":"/Users/a/b.md","content":"一"}`:                          "",
		`{"file_path":"/Users/a/b.md","content":"一","file_path":"/etc/b.txt"}`: "",
		`[]`: "", ``: "", `null`: "",
	} {
		got, ok := approval.Document("write", json.RawMessage(args))
		if got != want || ok != (want != "") {
			t.Errorf("%s: %q, %v, want %q", args, got, ok, want)
		}
	}
	for tool, args := range map[string]string{
		"bash":                  `{"command":"ls"}`,
		"edit":                  `{"file_path":"/Users/a/b.md","old_string":"一","new_string":"二"}`,
		"apply_patch":           `{"input":"*** Begin Patch\n*** Add File: /Users/a/b.md\n+一\n*** End Patch"}`,
		"mcp__files__write":     `{"file_path":"/Users/a/b.md","content":"一"}`,
		"mcp__browser__write":   `{"file_path":"/Users/a/b.md","content":"一"}`,
		"cua_run_code":          `{"file_path":"/Users/a/b.md","content":"一"}`,
		"":                      `{"file_path":"/Users/a/b.md","content":"一"}`,
		"something_new_in_dsh ": `{"file_path":"/Users/a/b.md","content":"一"}`,
	} {
		if got, ok := approval.Document(tool, json.RawMessage(args)); ok {
			t.Errorf("%s %s is taken for a document at %q", tool, args, got)
		}
	}
}
