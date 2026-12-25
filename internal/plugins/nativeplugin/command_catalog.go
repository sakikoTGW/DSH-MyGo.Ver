package nativeplugin

import "dsh-mygo/internal/ui/commandui"

// BindCommandCatalog connects a shell's current Host directory to the runtime.
// The source returns the catalog and the Session it belongs to in one read. A
// nil Session means that source's owner is no longer current. Empty or unavailable
// live catalogs replace, rather than supplement, the constructor's static list.
// The shell binds and reads this source on its UI thread, outside a logic call.
func (r *Runtime) BindCommandCatalog(source func() ([]commandui.HostCommand, commandui.Session)) {
	r.mu.Lock()
	r.commandCatalog = source
	r.mu.Unlock()
}

func (r *Runtime) commandCatalogSnapshot(expectedSession string) (*commandui.Registry, []commandui.HostCommand, commandui.Session, error) {
	r.mu.Lock()
	registry, source := r.commands, r.commandCatalog
	r.mu.Unlock()
	commands, session := r.options.Commands, r.commandSession()
	if source != nil {
		commands, session = source()
		if session == nil || session.SessionID() == "" {
			return nil, nil, nil, &Error{Code: CodeCommandInvalid, Path: "commandUi.catalog", Detail: "the command catalog owner is no longer current"}
		}
	}
	if expectedSession != "" && session != nil && session.SessionID() != expectedSession {
		return nil, nil, nil, &Error{Code: CodeCommandInvalid, Path: "commandUi.catalog", Detail: "the command catalog belongs to a different session"}
	}
	return registry, commands, session, nil
}

func commandCatalogCandidates(registry *commandui.Registry, hosts []commandui.HostCommand, session commandui.Session) ([]commandui.Candidate, error) {
	if registry == nil {
		return nil, nil
	}
	candidates, err := registry.Candidates(hosts, session)
	if err != nil {
		return nil, &Error{Code: CodeCommandInvalid, Path: "commandUi.candidates", Detail: err.Error()}
	}
	return candidates, nil
}

// CommandContributions evaluates only client contributions, before Host-directory
// adjudication. Bare and argued Enter both give an exact available contribution
// precedence, even when the Host catalog would reject that name in the menu.
func (r *Runtime) CommandContributions() ([]commandui.Candidate, error) {
	registry, _, session, err := r.commandCatalogSnapshot("")
	if err != nil {
		return nil, err
	}
	return commandCatalogCandidates(registry, nil, session)
}

// commandActivationCandidates reads a live source once and refuses a caller from
// another Session before availability or invocation. The contribution-first
// branch matches service.ts:255-270/327-350; menu enumeration still reports any
// available contribution/Host name collision through Commands.
func (r *Runtime) commandActivationCandidates(name, sessionID string) ([]commandui.Candidate, error) {
	registry, hosts, session, err := r.commandCatalogSnapshot(sessionID)
	if err != nil {
		return nil, err
	}
	contributions, err := commandCatalogCandidates(registry, nil, session)
	if err != nil {
		return nil, err
	}
	for _, candidate := range contributions {
		if candidate.Name == name {
			return []commandui.Candidate{candidate}, nil
		}
	}
	return commandCatalogCandidates(registry, hosts, session)
}
