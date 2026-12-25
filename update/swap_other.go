//go:build !darwin

package update

import "errors"

func exchange(a, b string) error { return errors.ErrUnsupported }

func systemVersion() (string, error) { return "", errors.ErrUnsupported }
