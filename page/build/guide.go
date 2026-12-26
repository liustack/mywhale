package build

import (
	"embed"
	"strings"
)

//go:embed guide.txt
var guide string

//go:embed examples
var examples embed.FS

// Examples are the pages in the guide, by their file names.
func Examples() map[string]string {
	list, err := examples.ReadDir("examples")
	if err != nil {
		panic(err) // they are in the program
	}
	all := map[string]string{}
	for _, e := range list {
		text, err := examples.ReadFile("examples/" + e.Name())
		if err != nil {
			panic(err)
		}
		all[e.Name()] = string(text)
	}
	return all
}

// Guide tells a whale how to make a page.
func Guide() string {
	pages := Examples()
	glow := pages["glow.html"] // only what differs from the first one
	glow = glow[strings.Index(glow, "import {"):strings.Index(glow, "</script>")]
	return strings.NewReplacer(
		"{{three}}", ThreeVersion,
		"{{addons}}", addonLines(),
		"{{globe}}", pages["globe.html"],
		"{{glow}}", glow,
	).Replace(guide)
}

func addonLines() string {
	var b strings.Builder
	for i, line := range imports() {
		b.WriteString("    " + line + "  " + threeAddons[i].what + "\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}
