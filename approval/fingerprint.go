package approval

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// Fingerprint identifies an action: the tool and its arguments. The order of
// keys and the spacing of the JSON do not change it. Numbers are compared as
// written, so 1 and 1.0 differ: a doubt ends in asking the user again.
//
// Absent arguments give ErrNoArgs, as nothing says two such calls do the
// same thing.
func Fingerprint(tool string, args json.RawMessage) (string, error) {
	trimmed := bytes.TrimSpace(args)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return "", ErrNoArgs
	}
	// encoding/json replaces bad bytes, which would make different arguments
	// look alike.
	if !utf8.Valid(args) {
		return "", fmt.Errorf("%w: not UTF-8", ErrBadJSON)
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	v, lossy, err := decode(dec)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrBadJSON, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return "", fmt.Errorf("%w: more than one value", ErrBadJSON)
	}
	canonical := trimmed
	// A lone surrogate escape also decodes to U+FFFD. Then only the very same
	// bytes count as the same action.
	if !lossy {
		if canonical, err = json.Marshal(v); err != nil {
			return "", fmt.Errorf("%w: %v", ErrBadJSON, err)
		}
	}
	h := sha256.New()
	fmt.Fprintf(h, "%d:%s", len(tool), tool)
	h.Write(canonical)
	return hex.EncodeToString(h.Sum(nil)), nil
}

// decode reads one value and refuses an object with the same key twice: which
// of the two the tool would obey is its choice, not ours. lossy says a string
// holds U+FFFD.
func decode(dec *json.Decoder) (v any, lossy bool, err error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, false, err
	}
	switch tok := tok.(type) {
	case string:
		return tok, strings.ContainsRune(tok, utf8.RuneError), nil
	case json.Delim:
		if tok == '[' {
			list := []any{}
			for dec.More() {
				item, l, err := decode(dec)
				if err != nil {
					return nil, false, err
				}
				list, lossy = append(list, item), lossy || l
			}
			v = list
		} else {
			object := map[string]any{}
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return nil, false, err
				}
				key := keyTok.(string)
				if _, ok := object[key]; ok {
					return nil, false, fmt.Errorf("key %q twice", key)
				}
				item, l, err := decode(dec)
				if err != nil {
					return nil, false, err
				}
				object[key] = item
				lossy = lossy || l || strings.ContainsRune(key, utf8.RuneError)
			}
			v = object
		}
		_, err = dec.Token() // the closing bracket
		return v, lossy, err
	default:
		return tok, false, nil
	}
}
