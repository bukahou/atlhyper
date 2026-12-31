//go:build !darwin

package mac

import "errors"

type system struct{}

func (system) Layout() (Layout, error) { return Layout{}, errors.New("这台不是 Mac") }
func (system) NICs() map[string]NIC    { return nil }

// Model 是哪一款；不是 Mac 的为空
func Model() string { return "" }
