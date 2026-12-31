//go:build !linux

package diskhealth

import (
	"context"
	"errors"
)

var errOnlyLinux = errors.New("只有 Linux 上读得了")

func Run() error { return errOnlyLinux }

func KeepOnNode(context.Context) error { return errOnlyLinux }
