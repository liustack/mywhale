//go:build !darwin

package live

import "errors"

func clone(string, string) error { return errors.ErrUnsupported }
