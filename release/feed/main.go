// Command feed makes and checks the signed update information that installed
// apps read. release/release.sh runs it.
//
//	feed keygen [-keychain file]   make a key pair, the secret half goes to the keychain
//	feed stamp ...                 print what is linked into a release
//	feed sign ... <secret key      write the update information
//	feed check-key ... <secret key check that it belongs to a public key
//	feed verify ...                check it as an installed app does
//
// The secret key is only read from standard input and never printed.
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/update"
)

const keyItem = "mywhale-update-key"

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "feed:", err)
		os.Exit(1)
	}
}

func run(args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("say keygen, stamp, sign, check-key or verify")
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	keychain := fs.String("keychain", "", "keychain file, by default the login keychain")
	keys := fs.String("keys", "", "file with the public keys, one a line")
	version := fs.String("version", "", "version of the release")
	feed := fs.String("feed", "", "address of the update information (stamp), or its file")
	app := fs.String("app", "", "bundle identifier")
	target := fs.String("target", "", "kind of machine, such as darwin-arm64")
	minimum := fs.String("minimum-os", "", "oldest macOS it runs on")
	url := fs.String("url", "", "address of the archive")
	archive := fs.String("archive", "", "the archive")
	notes := fs.String("notes", "", "folder with the release notes, a file for each language of the app, such as en.md")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}

	switch args[0] {
	case "keygen":
		return keygen(*keychain, out)

	case "stamp":
		pub, err := readKeys(*keys)
		if err != nil {
			return err
		}
		stamp, err := update.Build{Version: *version, Feed: *feed, Keys: pub}.Stamp()
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, stamp)
		return err

	case "sign":
		secret, err := readSecret(in)
		if err != nil {
			return err
		}
		size, sum, err := digest(*archive)
		if err != nil {
			return err
		}
		said, err := readNotes(*notes)
		if err != nil {
			return err
		}
		file, err := update.SignManifest(update.Manifest{
			App: *app, Version: *version, Target: *target, MinimumOS: *minimum,
			Published: time.Now().UTC().Truncate(time.Second), Notes: said,
			URL: *url, Size: size, SHA256: sum,
		}, secret)
		if err != nil {
			return err
		}
		return os.WriteFile(*feed, file, 0o644)

	case "check-key":
		secret, err := readSecret(in)
		if err != nil {
			return err
		}
		pub, err := readKeys(*keys)
		if err != nil {
			return err
		}
		for _, k := range pub {
			if k.Equal(secret.Public()) {
				return nil
			}
		}
		return fmt.Errorf("the secret key does not belong to any key in %s", *keys)

	case "verify":
		pub, err := readKeys(*keys)
		if err != nil {
			return err
		}
		file, err := os.ReadFile(*feed)
		if err != nil {
			return err
		}
		m, err := update.OpenManifest(file, pub)
		if err != nil {
			return err
		}
		if *archive == "" { // only which version it offers
			_, err := fmt.Fprintln(out, m.Version)
			return err
		}
		size, sum, err := digest(*archive)
		if err != nil {
			return err
		}
		for _, c := range []struct{ what, got, want string }{
			{"version", m.Version, *version},
			{"app", m.App, *app},
			{"target", m.Target, *target},
			{"address", m.URL, *url},
			{"size", fmt.Sprint(m.Size), fmt.Sprint(size)},
			{"SHA-256", m.SHA256, sum},
		} {
			if c.got != c.want {
				return fmt.Errorf("the %s is %q, want %q", c.what, c.got, c.want)
			}
		}
		_, err = fmt.Fprintln(out, m.Version)
		return err
	}
	return fmt.Errorf("unknown command %q", args[0])
}

// keygen puts a new secret key into the keychain and prints the public one.
// It never replaces a key that is there: without the old one, installed apps
// would not take updates any more.
func keygen(keychain string, out io.Writer) error {
	pub, secret, err := ed25519.GenerateKey(nil)
	if err != nil {
		return err
	}
	line := fmt.Sprintf("add-generic-password -a mywhale -s %s -l %q -w %s", keyItem, "mywhale update signing key", base64.StdEncoding.EncodeToString(secret.Seed()))
	if keychain != "" {
		line += fmt.Sprintf(" %q", keychain)
	}
	// Through standard input, because arguments can be seen by every program.
	cmd := exec.Command("/usr/bin/security", "-i")
	cmd.Stdin = strings.NewReader(line + "\n")
	msg, err := cmd.CombinedOutput()
	if err != nil || strings.Contains(string(msg), "returned") {
		return fmt.Errorf("the keychain did not take the key: %s", strings.TrimSpace(string(msg)))
	}
	_, err = fmt.Fprintln(out, base64.StdEncoding.EncodeToString(pub))
	return err
}

// readNotes reads what the release says about itself in every language of the app.
func readNotes(folder string) (map[string]string, error) {
	notes := map[string]string{}
	for _, tag := range locales.Catalog.Languages() {
		path := filepath.Join(folder, tag+".md")
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		text := strings.TrimSpace(string(b))
		if text == "" {
			return nil, fmt.Errorf("%s says nothing about the release", path)
		}
		notes[tag] = text
	}
	return notes, nil
}

func readSecret(in io.Reader) (ed25519.PrivateKey, error) {
	b, err := io.ReadAll(io.LimitReader(in, 1<<10))
	if err != nil {
		return nil, err
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("standard input does not hold a secret key")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

func readKeys(path string) ([]ed25519.PublicKey, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var keys []ed25519.PublicKey
	for _, line := range strings.Fields(string(b)) {
		k, err := update.ParsePublicKey(line)
		if err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, nil
}

func digest(path string) (int64, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	sum := sha256.New()
	n, err := io.Copy(sum, f)
	return n, hex.EncodeToString(sum.Sum(nil)), err
}
