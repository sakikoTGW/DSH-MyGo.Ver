package reacthost

import (
	"encoding/json"
	"fmt"
)

// Seat is the props the framework gives one slot registration: the runtime
// session, the locale dictionary, the store snapshot, and the inject-face
// hooks (official PropsRuntime + PropsStore + PropsLocale + InjectFace).
type Seat struct {
	SessionID string
	Locale    map[string]string
	Store     any
	Hooks     map[string]any
}

// RenderSeat renders one exported component with the seat props, so a plugin
// component sees the same props the official framework would hand it.
func (rt *Runtime) RenderSeat(modulePath string, exportName string, seat Seat) error {
	spec, err := json.Marshal(map[string]any{
		"sessionId": seat.SessionID,
		"locale":    seat.Locale,
		"store":     seat.Store,
		"hooks":     seat.Hooks,
	})
	if err != nil {
		return err
	}
	script := fmt.Sprintf("(function(){ var mod = require(%q); __renderSeat(mod[%q], %s); })()", modulePath, exportName, spec)
	return rt.Run(script)
}
