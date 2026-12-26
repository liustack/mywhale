package toolname_test

import (
	"testing"

	"github.com/liustack/mywhale/tools/toolname"
)

func TestOurs(t *testing.T) {
	for name, want := range map[string]string{
		"mcp__mywhale__memory_write": "memory_write", "mcp__mywhale-kit__trash_put": "trash_put", "mcp__mywhale-kit__load_tools": "load_tools",
		"bash": "", "mcp__notes__find": "", "mcp__mywhale-kits__find": "", "mcp__mywhale2__find": "", "mywhale__find": "",
	} {
		if got, ok := toolname.Ours(name); got != want || ok != (want != "") {
			t.Errorf("Ours(%s) = %q, %v", name, got, ok)
		}
	}
	if !toolname.Loads("mcp__mywhale-kit__load_tools") || toolname.Loads("mcp__notes__load_tools") {
		t.Error("Loads takes the wrong tool for the one that loads ours")
	}
}
