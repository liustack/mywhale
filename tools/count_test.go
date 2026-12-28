package tools_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/liustack/mywhale/tools"
)

// The docs say how many tools the whales get. The count is of the tools
// registered here, so adding or dropping one means fixing the docs too.
func TestTheDocsCountTheTools(t *testing.T) {
	standing, onDemand := len(tools.Names(tools.Standing)), len(tools.Names(tools.OnDemand))
	for file, says := range map[string][]string{
		"../AGENTS.md": {fmt.Sprintf("给鲸鱼用的 %d 个工具", standing+onDemand)},
		"../docs/internals/architecture.md": {
			fmt.Sprintf("| `mywhale` | 常驻，%d 个，", standing),
			fmt.Sprintf("| `mywhale-kit` | 按需，%d 个。", onDemand),
		},
	} {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range says {
			if !strings.Contains(string(text), s) {
				t.Errorf("%s does not say %q", file, s)
			}
		}
	}
}
