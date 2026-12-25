package app

import "dsh-mygo/internal/plugins/nativeplugin"

// nativeCommandRegistrations shares both commandUi name namespaces across this
// desktop's startup batch and every later plugin reconciliation. Registrations
// release their own names; closing one runtime never resets another's owner.
func (a *desktop) nativeCommandRegistrations() *nativeplugin.CommandRegistrations {
	if a.nativePlugins.Commands == nil {
		a.nativePlugins.Commands = &nativeplugin.CommandRegistrations{}
	}
	return a.nativePlugins.Commands
}
