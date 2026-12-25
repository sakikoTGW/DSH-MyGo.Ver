package nativeplugin

import "dsh-mygo/internal/plugins/shared/slotsapi"

// slot_contract.go is the runtime's copy of the official SlotMap / SlotFactoryMap
// declaration tables: one row per slot key an official client package declares,
// with the cardinality, scope and inline flag of that declaration.
//
// Why the runtime needs the table at all: upstream, kind is a property of the
// *declaration* (SlotMap[K] in the owning package), never of the registration.
// The registration only carries the kind-shaped options (keyed key, list id,
// chain select, hoc id/key, every kind's priority). A Go runtime has no
// declaration-merged types, so the declared kind of each official key lives
// here, exactly as slotsapi.SlotMap.Children turns a Go SlotMap into a children
// declaration (internal/plugins/shared/slotsapi/types.go:142-162).
//
// Sources: packages/client/*/src/client/contract/*.ts and the apply/registry
// files that declare SlotMap rows, e.g.
//
//	ui-layout/src/client/index.ts:70,75,89,96,107,121
//	ui-conversation/src/client/contract/slots.ts:207,229,283-389
//	ui-chat/src/client/chat/register-node-renderers.ts:45,63
//	ui-context-menu/src/client/index.ts:41,43
//	ui-renderer/src/client/registry.ts:44 ('root')
//	ui-workspace/src/client/index.ts:398,421,436 (toast/picker/factory rows)
//
// An official key not in this table is not an official declaration; the runtime
// treats it as one of its own extension seats (see slot_kindFor) and says so in
// SlotSeatNotes, so a typo never silently changes a slot's semantics.

// slotDeclaration is one SlotMap row: the dispatch fields only. The typed
// owner/keyProps/inject faces are TypeScript prop contracts; the runtime carries
// them as plain owner props (map[string]any) because Go has no prop types.
type slotDeclaration struct {
	Kind   slotsapi.SlotKind
	Scope  slotsapi.SlotScope
	Inline bool
}

// FactoryKind is the pseudo-kind the runtime reports for a Component Factory
// name (registerFactory, not a slot: it has no occupants, only a definition).
const FactoryKind = "factory"

// officialSlotDeclarations is the official SlotMap union. Keys are sorted so a
// reader can find one; the row itself names the declaring package in a comment
// only when it is not obvious from the domain.
var officialSlotDeclarations = map[string]slotDeclaration{
	// ui-renderer/src/client/registry.ts:44 — the a-priori shell seat.
	"root": {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},

	// ui-layout/src/client/index.ts (frame children).
	"sidebar":       {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},
	"main":          {Kind: slotsapi.KindKeyed, Scope: slotsapi.ScopeRoot},
	"rightbar":      {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},
	"shell.bottom":  {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},
	"shell.overlay": {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot},
	"shell.leading": {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},

	// ui-conversation/src/client/contract/slots.ts + apply.ts.
	"conversation.user.text.node":                {Kind: slotsapi.KindKeyed, Scope: slotsapi.ScopeSession, Inline: true},
	"conversation.user.text":                     {Kind: slotsapi.KindKeyed, Scope: slotsapi.ScopeSession, Inline: true},
	"main.conversation":                          {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeSessionMaybe},
	"conversation.header":                        {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeSessionMaybe},
	"conversation.header.leading":                {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},
	"conversation.session":                       {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeSession},
	"conversation.composer":                      {Kind: slotsapi.KindChain, Scope: slotsapi.ScopeSession},
	"conversation.composer.bar":                  {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeSessionMaybe},
	"conversation.composer.dock":                 {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession},
	"conversation.hero.frame":                    {Kind: slotsapi.KindHoc, Scope: slotsapi.ScopeRoot},
	"conversation.hero.brand.mark":               {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},
	"conversation.hero.workspace":                {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},
	"conversation.hero.agentPreset":              {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeSessionMaybe},
	"conversation.hero.options":                  {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession},
	"conversation.hero.workspace.directoryFlow":  {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},
	"conversation.input.dock":                    {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession},
	"conversation.input.overlay":                 {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession},
	"conversation.input.left":                    {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession},
	"conversation.input.right":                   {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession},
	"conversation.input.activity":                {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeSession},
	"conversation.input.attachments":             {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeSessionMaybe},
	"conversation.input.placeholder":             {Kind: slotsapi.KindChain, Scope: slotsapi.ScopeSession, Inline: true},
	"conversation.input.plan":                    {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeSession},
	"conversation.input.permission":              {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeSession},
	"conversation.input.model":                   {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeSession},
	"conversation.input.model.label":             {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeSession, Inline: true},
	"conversation.input.model.options":           {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession},
	"conversation.input.model.pane":              {Kind: slotsapi.KindKeyed, Scope: slotsapi.ScopeSession},
	"conversation.plan-review.actions":           {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession},
	"conversation.session.header":                {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeSession},
	"conversation.session.header.lineage":        {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeSession},
	"conversation.session.header.corner":         {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeSession},
	"conversation.session.header.actions":        {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession},
	"conversation.session.header.utilities":      {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession},
	"conversation.session.header.views.actions":  {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot},
	"conversation.session.panel.section":         {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession},
	"conversation.session.panel.section.actions": {Kind: slotsapi.KindKeyed, Scope: slotsapi.ScopeSession},
	"conversation.session.panel.environment.row": {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession},
	"conversation.session.panel.indicator":       {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession, Inline: true},
	"conversation.view":                          {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession},
	"conversation.trajectory.images":             {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeSession},
	"conversation.approval.card":                 {Kind: FactoryKind, Scope: slotsapi.ScopeSession},
	"conversation.approval.detail":               {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeSession},

	// ui-chat/src/client/chat/register-node-renderers.ts + contract/slots.ts.
	"conversation.chat.flow":              {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeSession},
	"conversation.chat.node":              {Kind: slotsapi.KindKeyed, Scope: slotsapi.ScopeSession},
	"conversation.chat.commandview":       {Kind: slotsapi.KindKeyed, Scope: slotsapi.ScopeSession},
	"conversation.chat.text-interaction":  {Kind: slotsapi.KindKeyed, Scope: slotsapi.ScopeSession},
	"conversation.chat.markdown.fence":    {Kind: slotsapi.KindHoc, Scope: slotsapi.ScopeSession},
	"conversation.chat.aside":             {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeSession},
	"conversation.chat.message.images":    {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeSession},
	"conversation.chat.user.images":       {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeSession},
	"conversation.chat.reasoning.body":    {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeSession},
	"conversation.chat.turnTail":          {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession},
	"conversation.chat.assistant-actions": {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession},
	"conversation.chat.user.before":       {Kind: slotsapi.KindChain, Scope: slotsapi.ScopeSession},
	"shell.quota-notice":                  {Kind: slotsapi.KindChain, Scope: slotsapi.ScopeRoot},

	// ui-sidebar + ui-workspace.
	"sidebar.workspaces":                       {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},
	"sidebar.workspaces.directoryFlow":         {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},
	"sidebar.workspaces.session.menu.item":     {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot},
	"sidebar.workspaces.session.row.action":    {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot},
	"sidebar.session.action":                   {Kind: slotsapi.KindHoc, Scope: slotsapi.ScopeRoot},
	"sidebar.session.row.leading":              {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot, Inline: true},
	"sidebar.session.row.trailing":             {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot, Inline: true},
	"sidebar.session.row.hover":                {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot},
	"sidebar.brand.mark":                       {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},
	"sidebar.brand.name":                       {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},
	"sidebar.toggle.badge":                     {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},
	"sidebar.settings":                         {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},
	"sidebar.panellist":                        {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot},
	"sidebar.panellist.trailing":               {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot, Inline: true},
	"sidebar.panellist.actions":                {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot},
	"sidebar.footer.action":                    {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot},
	"sidebar.right.tab.guide":                  {Kind: slotsapi.KindChain, Scope: slotsapi.ScopeSession},
	"sidebar.right.tab.guide.entry":            {Kind: slotsapi.KindKeyed, Scope: slotsapi.ScopeSession},
	"sidebar.right.tab.guide.actions":          {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot},
	"sidebar.right.tab.menu.item":              {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession},
	"sidebar.right.pane.tab":                   {Kind: slotsapi.KindKeyed, Scope: slotsapi.ScopeSession},
	"sidebar.right.pane.tab.title":             {Kind: slotsapi.KindKeyed, Scope: slotsapi.ScopeSession},
	"sidebar.right.tab.document":               {Kind: slotsapi.KindKeyed, Scope: slotsapi.ScopeSession},
	"sidebar.right.tab.document.action":        {Kind: slotsapi.KindKeyed, Scope: slotsapi.ScopeSession},
	"sidebar.right.tab.document.actions":       {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession},
	"sidebar.right.tab.document.unpreviewable": {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession},
	"sidebar.right.tab.files.actions":          {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession},

	// ui-settings/src/client/contract/slots.ts.
	"settings.section":                     {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot},
	"settings.section.icon":                {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot, Inline: true},
	"settings.section.view":                {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot},
	"settings.general.item":                {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot},
	"settings.onboarding":                  {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot},
	"settings.action":                      {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot},
	"settings.header":                      {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},
	"settings.trigger":                     {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},
	"settings.close":                       {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},
	"settings.launcher":                    {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},
	"settings.notice":                      {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},
	"settings.launcher.notifications":      {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},
	"settings.models.provider-card":        {Kind: slotsapi.KindKeyed, Scope: slotsapi.ScopeRoot},
	"settings.models.footer":               {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot},
	"settings.models.sign-in":              {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},
	"settings.remoteConnection.content":    {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},
	"settings.remoteConnection.extensions": {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot},

	// ui-plugin-manager/src/client/slot-contract.ts.
	"plugins.item":              {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot},
	"plugins.tab":               {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot},
	"plugins.add.actions":       {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot},
	"plugins.detail.actions":    {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot},
	"plugins.detail.badge":      {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot},
	"plugins.detail.section":    {Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot},
	"plugins.bundle.activation": {Kind: slotsapi.KindKeyed, Scope: slotsapi.ScopeRoot},
	"plugins.bundle.config":     {Kind: slotsapi.KindKeyed, Scope: slotsapi.ScopeRoot},
	"plugins.row.config":        {Kind: slotsapi.KindKeyed, Scope: slotsapi.ScopeRoot},

	// ui-context-menu/src/client/index.ts:41,43.
	"contextMenu.icon":    {Kind: slotsapi.KindKeyed, Scope: slotsapi.ScopeRoot, Inline: true},
	"contextMenu.content": {Kind: slotsapi.KindKeyed, Scope: slotsapi.ScopeRoot},

	// ui-deliverables/src/client/index.ts:70,93.
	"deliverables.file.actions":        {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession},
	"deliverables.review.file.actions": {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession},

	// ui-tool, ui-session-panel, ui-model-selection, ui-workspace factories' holes.
	"tool.call.toolview":              {Kind: slotsapi.KindKeyed, Scope: slotsapi.ScopeSession},
	"tool.call.images":                {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeSession},
	"workspace.picker.directoryFlow":  {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},
	"workspace.toast":                 {Kind: slotsapi.KindKeyed, Scope: slotsapi.ScopeRoot},
	"workspace.toast.content":         {Kind: FactoryKind, Scope: slotsapi.ScopeRoot},
	"workspace.picker":                {Kind: FactoryKind, Scope: slotsapi.ScopeRoot},
	"contextMenu.button":              {Kind: FactoryKind, Scope: slotsapi.ScopeRoot},
	"conversation.session.panel.fold": {Kind: FactoryKind, Scope: slotsapi.ScopeRoot},
	"sidebar.panel.icon":              {Kind: FactoryKind, Scope: slotsapi.ScopeRoot},
	"sidebar.files.tree":              {Kind: FactoryKind, Scope: slotsapi.ScopeRoot},
	"sidebar.files.navigator":         {Kind: FactoryKind, Scope: slotsapi.ScopeSession},
	"sidebar.files.navigator.toggle":  {Kind: FactoryKind, Scope: slotsapi.ScopeSession},
}

// factoryLocalDeclaration is one official caller-selectable local Component
// position of a Factory (official FactoryLocalSlotDef,
// ui-slots/src/index.ts:143-146): the data scope its declaration gives it. The
// typed props share is a TypeScript-only contract and has no runtime value.
type factoryLocalDeclaration struct {
	Scope slotsapi.SlotScope
}

// officialFactoryLocalSlots is the official SlotFactoryMap local position table:
// factory name -> caller-selectable position -> declaration. Only the Factories
// that declare positions appear. `sidebar.files.tree` declares `accessory` with
// scope root (ui-sidebar-files/src/client/index.ts:166 registration,
// FileTree.tsx:114-127 SlotFactoryMap row, :307 the definition's useFactorySlot).
var officialFactoryLocalSlots = map[string]map[string]factoryLocalDeclaration{
	"sidebar.files.tree": {
		"accessory": {Scope: slotsapi.ScopeRoot},
	},
}

// officialFactoryLocalSlot reports the official declaration of one Factory local
// position. A position the table does not carry is not an official declaration:
// the document's own spec (ir.factories[].slots) decides it.
func officialFactoryLocalSlot(factory, local string) (factoryLocalDeclaration, bool) {
	positions, ok := officialFactoryLocalSlots[factory]
	if !ok {
		return factoryLocalDeclaration{}, false
	}
	declaration, ok := positions[local]
	return declaration, ok
}

// factoryLocalSlotDef builds the slotsapi declaration of one Factory local
// position: the scope the document's IR declaration states, otherwise the
// official table's, otherwise root. ir.validateFactories rejects a document whose
// scope contradicts an official declaration, so the two never disagree here.
func factoryLocalSlotDef(decl *FactoryDecl, factory, local string) slotsapi.FactoryLocalSlotDef {
	if declared, ok := decl.LocalScope(local); ok && declared != "" {
		return slotsapi.FactoryLocalSlotDef{Scope: slotsapi.SlotScope(declared)}
	}
	if official, ok := officialFactoryLocalSlot(factory, local); ok {
		return slotsapi.FactoryLocalSlotDef{Scope: official.Scope}
	}
	return slotsapi.FactoryLocalSlotDef{Scope: slotsapi.ScopeRoot}
}

// slotDeclarationFor returns the official declaration of one slot or factory
// name.
func slotDeclarationFor(name string) (slotDeclaration, bool) {
	declaration, ok := officialSlotDeclarations[name]
	return declaration, ok
}

// slotKindFor resolves the dispatch kind of one slot name. An official key uses
// its declared kind; any other supported name is one of the runtime's own
// extension seats and keeps the runtime's historical ordered-list semantics
// (every contribution renders), which is a documented superset rather than a
// silent guess about an official key. A name outside every supported domain has
// no seat at all and reports unsupportedKind.
func slotKindFor(name string) (slotsapi.SlotKind, bool) {
	if declaration, ok := slotDeclarationFor(name); ok {
		if declaration.Kind == FactoryKind {
			return "", false
		}
		return declaration.Kind, true
	}
	if supportedSlot(name) {
		return slotsapi.KindList, true
	}
	return "", false
}

// slotScopeFor resolves the declared scope of one slot name; an extension seat
// is root-scoped (it has no Session binding of its own).
func slotScopeFor(name string) slotsapi.SlotScope {
	if declaration, ok := slotDeclarationFor(name); ok {
		return declaration.Scope
	}
	return slotsapi.ScopeRoot
}

// slotInlineFor reports the declared inline flag: an inline slot renders span
// anchors and inline error placeholders instead of block wrappers.
func slotInlineFor(name string) bool {
	if declaration, ok := slotDeclarationFor(name); ok {
		return declaration.Inline
	}
	return false
}

// slotSpecFor builds the slotsapi dispatch spec of one slot name.
func slotSpecFor(name string) (slotsapi.SlotSpec, bool) {
	kind, ok := slotKindFor(name)
	if !ok {
		return slotsapi.SlotSpec{}, false
	}
	return slotsapi.SlotSpec{
		Kind:   kind,
		Scope:  slotScopeFor(name),
		Inline: slotInlineFor(name),
	}, true
}

// slotContractChildren is the children declaration the framework shell entry
// registers: every official slot key with its declared spec, so a registration
// into an official key is validated against its declared cardinality exactly as
// upstream's declaration merge validates a typed call site.
func slotContractChildren() slotsapi.ChildrenDecl {
	children := make(slotsapi.ChildrenDecl, 0, len(officialSlotDeclarations))
	for name, declaration := range officialSlotDeclarations {
		// 'root' is the a-priori declaration the registry already seeds; a
		// children table may not re-declare it.
		if declaration.Kind == FactoryKind || name == "root" {
			continue
		}
		children = append(children, slotsapi.ChildDecl{
			Name: name,
			Spec: slotsapi.SlotSpec{Kind: declaration.Kind, Scope: declaration.Scope, Inline: declaration.Inline},
		})
	}
	return children
}

// slotKindName renders a kind for diagnostics and the plugin panel.
func slotKindName(kind slotsapi.SlotKind) string {
	if kind == "" {
		return "extension"
	}
	return string(kind)
}
