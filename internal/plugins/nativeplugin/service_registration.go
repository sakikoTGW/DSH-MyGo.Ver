package nativeplugin

import "sync"

// OwnRegistration ties a service contribution to both its VM and an enclosing
// ctx.inject callback fiber. Either owner may release it; cleanup runs once.
func (b *ServiceBinding) OwnRegistration(cleanup func()) {
	if cleanup == nil {
		return
	}
	var once sync.Once
	dispose := func() { once.Do(cleanup) }
	b.OnDispose(dispose)
	if runtime, ok := b.host.api.(*Runtime); ok {
		runtime.ownInjectionDispose(dispose)
	}
}
