//go:build !windows

package app

import "github.com/egoist/mygo"

func pocketFocusedInput(*mygo.Window) (mygo.Rectangle, bool) {
	return mygo.Rectangle{}, false
}
