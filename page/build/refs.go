package build

import (
	"encoding/base64"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
)

// place says where an address in a page leads.
type place int

const (
	inside  place = iota // it has the thing in it, or is a place in the page
	beside               // a file
	outside              // the network
)

var schemed = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)

// leads sorts an address, and gives the path of a file without what follows it.
func leads(ref string) (at place, path, fragment string) {
	ref = strings.TrimSpace(ref)
	if ref == "" || ref[0] == '#' {
		return inside, "", ""
	}
	if strings.HasPrefix(ref, "//") {
		return outside, "", ""
	}
	path = ref
	if scheme := strings.ToLower(schemed.FindString(ref)); scheme != "" {
		switch scheme {
		case "data:", "blob:", "about:", "javascript:", "mailto:", "tel:":
			return inside, "", ""
		case "file:":
			path = strings.TrimPrefix(ref[len(scheme):], "//")
		default:
			return outside, "", ""
		}
	}
	path, fragment, _ = strings.Cut(path, "#")
	path, _, _ = strings.Cut(path, "?")
	if plain, err := url.PathUnescape(path); err == nil {
		path = plain
	}
	return beside, path, fragment
}

func from(dir, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(dir, filepath.FromSlash(path))
}

// assets are the files that go into a page as they are, and what they are served
// as.
var assets = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".avif": "image/avif", ".svg": "image/svg+xml", ".ico": "image/x-icon", ".bmp": "image/bmp",
	".mp3": "audio/mpeg", ".wav": "audio/wav", ".ogg": "audio/ogg", ".m4a": "audio/mp4", ".aac": "audio/aac", ".flac": "audio/flac",
	".mp4": "video/mp4", ".webm": "video/webm", ".mov": "video/quicktime", ".vtt": "text/vtt",
	".woff2": "font/woff2", ".woff": "font/woff", ".ttf": "font/ttf", ".otf": "font/otf",
	".glb": "model/gltf-binary", ".bin": "application/octet-stream", ".hdr": "application/octet-stream", ".wasm": "application/wasm",
}

// texts are the files a script gets as text.
var texts = map[string]bool{".txt": true, ".md": true, ".csv": true, ".tsv": true, ".glsl": true, ".vert": true, ".frag": true, ".xml": true}

func ext(path string) string { return strings.ToLower(filepath.Ext(path)) }

func dataURL(path string, content []byte) string {
	return "data:" + assets[ext(path)] + ";base64," + base64.StdEncoding.EncodeToString(content)
}

// source is one address of a srcset, with the size behind it.
type source struct{ ref, size string }

// sources takes a srcset apart. An address in it ends at a space, or at a comma
// before one, as data: URLs have commas in them.
func sources(srcset string) []source {
	var all []source
	for rest := strings.TrimLeft(srcset, " \t\r\n,"); rest != ""; rest = strings.TrimLeft(rest, " \t\r\n,") {
		end := strings.IndexAny(rest, " \t\r\n")
		if end < 0 {
			end = len(rest)
		}
		s := source{ref: rest[:end]}
		rest = rest[end:]
		if ref := strings.TrimRight(s.ref, ","); ref != s.ref {
			s.ref = ref
		} else {
			s.size, rest, _ = strings.Cut(rest, ",")
			s.size = strings.TrimSpace(s.size)
		}
		all = append(all, s)
	}
	return all
}
