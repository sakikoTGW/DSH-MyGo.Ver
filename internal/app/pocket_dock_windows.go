package app

import (
	"syscall"

	"github.com/egoist/mygo"
)

const pocketDockSubclass = 0x504f434b

var (
	pocketProc     uintptr
	pocketSetOwner = rightbarDragUser32.NewProc("SetWindowLongPtrW")
	pocketMoves    = map[uintptr]*pocketMove{}
)

type pocketMove struct {
	s    *shelfController
	move rightbarWindowMove
}

// Set the Win32 owner without making this a child control. A detached
// Pocket must stay independently usable when the main window is minimized.
func ownPocketWindow(w, main *mygo.Window, attached bool) {
	var owner uintptr
	if attached && main != nil && !main.IsDestroyed() {
		owner = main.NativeHandle()
	}
	if pocketSetOwner.Find() == nil {
		pocketSetOwner.Call(w.NativeHandle(), ^uintptr(7), owner)
	} // GWLP_HWNDPARENT = -8
}

func installPocketDrag(s *shelfController) {
	if pocketProc == 0 {
		pocketProc = syscall.NewCallback(pocketDockProc)
	}
	hwnd := s.window.NativeHandle()
	if ok, _, _ := rightbarSetSubclass.Call(hwnd, pocketProc, pocketDockSubclass, 0); ok != 0 {
		pocketMoves[hwnd] = &pocketMove{s: s}
	}
}

func pocketDockProc(hwnd, msg, wp, lp, id, data uintptr) uintptr {
	state := pocketMoves[hwnd]
	if state == nil || state.s.window == nil {
		result, _, _ := rightbarDefSubclass.Call(hwnd, msg, wp, lp)
		return result
	}
	s := state.s
	p := &s.pocket
	switch msg {
	case 0x231: // WM_ENTERSIZEMOVE
		state.move.begin(s.window.Bounds())
	case 0x216: // WM_MOVING, never a resize
		if state.move.active {
			if !p.moving {
				p.motion.kind = ""
				p.fluid = pocketFluid{joined: !p.layout.Detached}
				p.moving = true
				s.window.Invalidate()
			}
			state.move.moved = true
		}
	case 0x1f:
		state.move.canceled = true
	case 0x100, 0x104:
		if wp == 0x1b {
			state.move.canceled = true
		}
	case 0x82:
		p.fluid = pocketFluid{}
		delete(pocketMoves, hwnd)
		rightbarRemoveSubclass.Call(hwnd, pocketProc, pocketDockSubclass)
	}
	result, _, _ := rightbarDefSubclass.Call(hwnd, msg, wp, lp)
	if msg == 0x232 && p.moving && s.window != nil {
		if esc, _, _ := rightbarGetKey.Call(0x1b); esc&0x8000 != 0 {
			state.move.canceled = true
		}
		moved := state.move.finish(s.window.Bounds())
		s.trackPocketGlass(s.window.Bounds())
		dock := p.fluid.joined
		s.later(func() {
			p.moving = false
			if moved {
				s.setPocketDetached(!dock)
			} else {
				p.fluid = pocketFluid{}
				s.fitPocket()
				s.refresh()
			}
		})
	}
	return result
}
