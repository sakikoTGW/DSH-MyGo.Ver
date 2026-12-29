package slots

// CommandTarget is a host-owned target available to command providers.
type CommandTarget struct {
	ID, Title string
}

// CommandContext is the current host state, read afresh by dynamic providers.
type CommandContext struct {
	CanPickProject, Connected, Connecting, Running bool
	ProjectPath, SessionID                         string
	Projects, Sessions                             []CommandTarget
}

// CommandHost is the narrow surface available to a command contribution.
type CommandHost interface {
	HostCommandContext() CommandContext
	HostRunCommand(id, target string)
}

// Command is one executable action. The kernel does not own application actions.
type Command struct {
	ID, Label, Shortcut string
	Keywords            []string
	Run                 func()
}

// ShortcutCommandsContribution supplies native shortcut actions dynamically.
// It is unrelated to the Host slash-command service and does not edit host UI.
type ShortcutCommandsContribution struct {
	ID, Owner       string
	Order, Priority int
	// NavigationTargets marks providers that only enumerate sessions or
	// workspaces. Global search already indexes those targets directly.
	NavigationTargets bool
	Provide           func(CommandHost) []Command
}

var commands registry[ShortcutCommandsContribution]

// RegisterShortcutCommands registers one provider and returns idempotent cleanup for
// this registration only. A higher-priority (or equally-prioritized later)
// contribution with the same ID shadows it until that registration is removed.
func RegisterShortcutCommands(contribution ShortcutCommandsContribution) func() {
	if contribution.ID == "" || contribution.Provide == nil {
		return noopCleanup
	}
	return commands.register(contribution, contribution.ID, contribution.Order, contribution.Priority)
}

// ShortcutCommands refreshes native shortcut-command providers in stable Order,
// outside the registry lock. This catalogue is separate from Host slash commands.
// Priority layering is a native extension, not the official client's duplicate-ID
// registration contract. Replacing an action preserves its first position.
// Returned slices, including Keywords, are independent of provider-owned slices.
func ShortcutCommands(host CommandHost) []Command {
	return shortcutCommands(host, true)
}

// ShortcutActions preserves live action providers without enumerating navigation targets.
func ShortcutActions(host CommandHost) []Command {
	return shortcutCommands(host, false)
}

func shortcutCommands(host CommandHost, includeTargets bool) []Command {
	entries := commands.snapshot()
	result := make([]Command, 0)
	positions := make(map[string]int)
	type winner struct {
		priority int
		sequence uint64
	}
	winners := make(map[string]winner)
	for _, entry := range entries {
		if entry.value.NavigationTargets && !includeTargets {
			continue
		}
		for _, command := range entry.value.Provide(host) {
			if command.ID == "" || command.Label == "" || command.Run == nil {
				continue
			}
			position, exists := positions[command.ID]
			if exists {
				current := winners[command.ID]
				if !registrationWins(entry.priority, entry.sequence, current.priority, current.sequence) {
					continue
				}
			} else {
				position = len(result)
				positions[command.ID] = position
				result = append(result, Command{})
			}
			command.Keywords = append([]string(nil), command.Keywords...)
			result[position] = command
			winners[command.ID] = winner{priority: entry.priority, sequence: entry.sequence}
		}
	}
	return result
}
