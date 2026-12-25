package app

import (
	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/plugins/nativeplugin"
	"dsh-mygo/internal/ui/commandui"
)

// A captured command action belongs to the Session and connection that produced
// its row. Its source may read newer snapshots of that same owner, never another
// Session or a replacement Host connection.
type nativeCommandOwner struct {
	sessionID string
	client    *dsh.Client
}

func (owner nativeCommandOwner) current(a *desktop, sessionID string) bool {
	return sessionID != "" && owner.sessionID == sessionID && a.sessionID == sessionID && a.client == owner.client
}

func (a *desktop) bindNativeCommandCatalog(runtime *nativeplugin.Runtime) nativeCommandOwner {
	owner := nativeCommandOwner{sessionID: a.sessionID, client: a.client}
	runtime.BindCommandCatalog(func() ([]commandui.HostCommand, commandui.Session) {
		if !owner.current(a, owner.sessionID) {
			return nil, nil
		}
		session := nativeplugin.BoundCommandSession(owner.sessionID)
		commands, failure, ready := a.hostCommandSnapshotState()
		if failure != "" || !ready {
			return nil, session
		}
		hosts := make([]commandui.HostCommand, 0, len(commands))
		english := menuLanguage(a)
		for _, command := range commands {
			label, description := command.Name, command.Description
			if face, ok := hostCommandFaces[builtinCommandCapability(command)]; ok {
				label, description = face.label, face.description
				if english {
					label, description = face.labelEn, face.descriptionEn
				}
			}
			hosts = append(hosts, commandui.HostCommand{Name: command.Name, Label: label, Description: description})
		}
		return hosts, session
	})
	return owner
}

func (a *desktop) nativeCommandCandidatePass(contributionsOnly bool) ([]nativeCommandCandidate, error) {
	if a.sessionID == "" {
		return nil, nil
	}
	var result []nativeCommandCandidate
	for _, runtime := range a.nativePlugins.Runtimes {
		owner := a.bindNativeCommandCatalog(runtime)
		var commands []commandui.Candidate
		var err error
		if contributionsOnly {
			commands, err = runtime.CommandContributions()
		} else {
			commands, err = runtime.Commands()
		}
		if err != nil {
			return nil, err
		}
		for _, command := range commands {
			spec := command.UI
			if command.Host {
				spec = command.Decoration
			}
			if spec.Action != nil || spec.PopupSelect != nil {
				result = append(result, nativeCommandCandidate{runtime: runtime, command: command, owner: owner})
			}
		}
	}
	return result, nil
}

func (a *desktop) nativeCommandMenuFailure(err error) []triggerItem {
	label := "命令不可用"
	if menuLanguage(a) {
		label = "Commands unavailable"
	}
	return []triggerItem{{name: label, description: err.Error(), disabled: true, section: sectionCommands}}
}
