package reacthost

import (
	"github.com/egoist/mygo/ui"
)

// Driver is the frame-side half: each frame it runs the work React scheduled
// (timer callbacks from the scheduler) and then materializes the host's shadow
// tree, so a state update or an effect re-renders without a manual flush.
type Driver struct {
	Host    *Host
	Runtime *Runtime
}

// NewDriver pairs a host and its runtime.
func NewDriver(host *Host, runtime *Runtime) *Driver {
	return &Driver{Host: host, Runtime: runtime}
}

// Frame is the frame entry a window or tester mounts: it pumps scheduled work
// and then builds the tree into the context.
func (d *Driver) Frame(c *ui.Context) {
	d.View(c)
}

// View pumps scheduled work and returns the tree as one element.
func (d *Driver) View(c *ui.Context) ui.Element {
	if d.Runtime != nil {
		if _, err := d.Runtime.Pump(200); err != nil {
			// A failing scheduler callback must not take the frame down; the
			// message reaches the console the runtime installed.
		}
	}
	return d.Host.View(c)
}
