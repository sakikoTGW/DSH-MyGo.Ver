//go:build !windows

package app

import "github.com/egoist/mygo"

func setPocketFrame(*mygo.Window)                      {}
func ownPocketWindow(*mygo.Window, *mygo.Window, bool) {}
func installPocketDrag(*shelfController)               {}
