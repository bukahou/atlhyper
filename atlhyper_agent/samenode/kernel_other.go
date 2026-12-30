//go:build !linux

package samenode

import (
	"errors"
	"net/netip"
)

// thisKernel 只有 Linux 的节点收 Pod 送来的
type thisKernel struct{}

var errNotLinux = errors.New("只在 Linux 上看得出来")

func (thisKernel) routeTo(netip.Addr) (route, error) { return route{}, errNotLinux }

func (thisKernel) link(uint32) (link, error) { return link{}, errNotLinux }

func (thisKernel) links() ([]link, error) { return nil, errNotLinux }
