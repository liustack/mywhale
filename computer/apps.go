package computer

import (
	"regexp"
	"slices"
	"strings"
)

const keychainAccess = "com.apple.keychainaccess"

// offLimits are applications no whale operates, whatever the user would say: they
// hold passwords, give out permissions, or run any command around the approvals.
// Each is the start of a bundle identifier, in lower case.
var offLimits = []string{
	keychainAccess, "com.apple.passwords", "com.apple.systempreferences",
	"com.1password.", "com.agilebits.onepassword", "com.bitwarden.desktop", "com.lastpass.", "com.dashlane.",
	"org.keepassxc.", "org.keepassx.", "com.hicknhacksoftware.macpass", "com.keepassium.", "com.markmcguill.strongbox",
	"com.keepersecurity.passwordmanager", "com.callpod.keepermac", "com.nordsec.nordpass", "me.proton.pass.",
	"in.sinew.enpass-desktop", "com.outercorner.secrets", "app.elpass.", "com.sibersystems.roboform",
	"com.apple.terminal", "com.googlecode.iterm2", "com.mitchellh.ghostty", "dev.warp.", "net.kovidgoyal.kitty",
	"org.alacritty", "com.github.wez.wezterm", "co.zeit.hyper", "com.raphaelamorim.rio", "org.tabby",
	"com.liustack.mywhale",
}

// OffLimits says whether no whale may operate the application with that bundle
// identifier.
func OffLimits(id string) bool {
	id = strings.ToLower(id)
	return slices.ContainsFunc(offLimits, func(start string) bool { return strings.HasPrefix(id, start) })
}

var shutOut = regexp.MustCompile(`Not allowed: (.+) \[[^\[\]]*\]\.`)

// ShutOut finds in what a tool said the application that macOS kept the helper
// from, because the user picked others only.
func ShutOut(output string) (app string, ok bool) {
	m := shutOut.FindStringSubmatch(output)
	if m == nil {
		return "", false
	}
	return m[1], true
}
