//go:build !linux

package namedfiles

import (
	"errors"
	"os"
)

var errNotLinux = errors.New("这种系统上还读不了点名的文件")

func openChecked(string) (*held, error) { return nil, errNotLinux }
func byNumber(file *os.File) string     { return file.Name() }
