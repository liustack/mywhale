package build

import (
	"embed"
	"io/fs"
	"path"
	"slices"
	"strings"
)

// Libraries come with the command, as their makers publish them, and get into a
// page by the name everybody imports them by. How to bring one up to date is in
// docs/internals/release.md.
//
//go:embed lib
var libraries embed.FS

const (
	three        = "three"
	ThreeVersion = "0.188.0"
	addons       = "addons/"
)

// library finds what a script imports by a bare name. It gives the file in
// lib/three, "" when there is none, and says whether the name is of a library we
// have at all.
func library(name string) (file string, known bool) {
	if name == three {
		return "three.module.js", true
	}
	rest, ok := strings.CutPrefix(name, three+"/")
	if !ok {
		return "", false
	}
	for _, folder := range []string{addons, "examples/jsm/"} {
		if addon, ok := strings.CutPrefix(rest, folder); ok {
			file = addons + strings.TrimSuffix(addon, ".js") + ".js"
			if _, err := fs.Stat(libraries, path.Join("lib", three, file)); err == nil {
				return file, true
			}
		}
	}
	return "", true
}

// threeAddons are the ones worth telling of. The other files are used by them.
var threeAddons = []struct{ name, file, what string }{
	{"OrbitControls", "controls/OrbitControls.js", "drag to turn, scroll to come closer"},
	{"CSS2DRenderer, CSS2DObject", "renderers/CSS2DRenderer.js", "labels in HTML that follow a place"},
	{"RoundedBoxGeometry", "geometries/RoundedBoxGeometry.js", "a box with round edges"},
	{"RoomEnvironment", "environments/RoomEnvironment.js", "soft light and reflections without a picture"},
	{"EffectComposer", "postprocessing/EffectComposer.js", "effects over the whole picture, with the next three"},
	{"RenderPass", "postprocessing/RenderPass.js", "always the first pass"},
	{"UnrealBloomPass", "postprocessing/UnrealBloomPass.js", "glow"},
	{"OutputPass", "postprocessing/OutputPass.js", "always the last pass"},
}

// imports are the lines that bring in the addons, as in the documentation of
// three.js.
func imports() []string {
	var all []string
	for _, a := range threeAddons {
		all = append(all, `import { `+a.name+` } from "`+three+`/`+addons+a.file+`";`)
	}
	return all
}

func addonNames() string {
	var all []string
	for _, a := range threeAddons {
		all = append(all, three+"/"+addons+a.file)
	}
	slices.Sort(all)
	return strings.Join(all, ", ")
}
