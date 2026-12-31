//go:build !linux

package sight

import "errors"

func closeAndRunAgain([]Place, string) error { return errors.New("只有 Linux 有") }
