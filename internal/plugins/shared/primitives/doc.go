// Package primitives renders the official DeepSeek Harness `ui-primitives`
// component set as MyGo native widgets.
//
// # Purpose
//
// The native plugin layer compiles official client plugins (TSX plus CSS
// modules) to an IR node tree and draws it with package ui. That tree names
// primitives by the tag they were imported as — `Button`, `Checkbox`,
// `MenuSurface` and so on — and this package turns one such node into a
// ui.Element whose geometry, colors and interaction match the official
// component. Nothing here touches React, the DOM or CSS: the visual numbers
// are copied from the component's own `*.module.css`, and colors come from
// Palette, which resolves the official `--dsw-*` tokens this project's
// display preferences already use.
//
// # Wiring
//
// A component takes a *ui.Context and a typed props struct, and returns the
// element. Each struct field documents the IR attribute it carries, so the
// runtime that owns the IR decodes a node's attributes into the struct
// directly; Render* functions do the same for a runtime binding (see
// Binding), and decode the attributes themselves:
//
//	ui.ButtonBase ... // Go callers use the props structs directly
//	el := primitives.Button(c, pal, primitives.ButtonProps{Label: "Save", Variant: primitives.ButtonPrimary, OnClick: save})
//
// This package never imports the nativeplugin package that owns the IR, so
// either side can move without a cycle: the IR types stay there, and the
// binding interface here is structural.
//
// # Coverage
//
// `.research/native-plugin/primitives.md` lists every export of the official
// package and says whether it is supported, partial, or unsupported, with the
// official source file and line for each. Partial components document their
// difference in their own doc comment.
package primitives
