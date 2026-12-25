package userquestions

import "dsh-mygo/internal/plugins/shared/slotsapi"

// The three official seats this package contributes to.
const (
	// SlotComposer is the selector-routed replacement of the resident composer
	// (ui-conversation contract, `conversation.composer`: chain, session).
	SlotComposer = "conversation.composer"
	// SlotPlanReviewActions is the child list of the plan card, declared by
	// this package's composer registration (`conversation.plan-review.actions`:
	// list, session).
	SlotPlanReviewActions = "conversation.plan-review.actions"
	// SlotChatNode is the final Chat node renderer table
	// (`conversation.chat.node`: keyed, session).
	SlotChatNode = "conversation.chat.node"
	// ChatNodeKey is the keyed entry this package owns: the settled batch
	// (`question-reply`, client/index.ts:396-400).
	ChatNodeKey = "question-reply"
)

// Registrant names this feature in registration diagnostics.
const Registrant = "ui-user-questions"

// Seat is one slot registration this package contributes, expressed as the
// declaration fields a Go host validates a registration against: the seat name,
// its declared kind and scope, and what the registration carries.
//
// Upstream states kind and scope once, in the declaration-merged SlotMap; a Go
// host carries them in a SlotMap value built from Seats (slotsapi.SlotMap).
type Seat struct {
	// Name is the slot key the entry contributes into.
	Name string
	// Kind is the declared cardinality of that slot.
	Kind slotsapi.SlotKind
	// Scope is the declared data scope of that slot.
	Scope slotsapi.SlotScope
	// Key is the keyed dispatch key; empty unless Kind is KindKeyed.
	Key string
	// Locale is the dictionary namespace of the entry's copy.
	Locale string
	// Store is the declared store seat (its persistence key), if any.
	Store string
	// Inject names the business-face members the entry's inject factory
	// returns.
	Inject []string
	// Select reports whether the entry routes a chain by its selector.
	Select bool
	// Children are the child slots this entry declares and may render.
	Children slotsapi.ChildrenDecl
}

// ComposerSeat is the composer takeover registration (client/index.ts:382-393).
func ComposerSeat() Seat {
	children := slotsapi.SlotMap{
		SlotPlanReviewActions: {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession},
	}.Children()
	return Seat{
		Name:     SlotComposer,
		Kind:     slotsapi.KindChain,
		Scope:    slotsapi.ScopeSession,
		Locale:   Namespace,
		Store:    DraftPersistenceKey,
		Inject:   []string{"keyedHooks.questionCard"},
		Select:   true,
		Children: children,
	}
}

// PlanReviewActionsSeat is the plan card's action list, declared by the
// composer registration above (client/index.ts:390 and contract/slots.ts:18-23).
func PlanReviewActionsSeat() Seat {
	return Seat{
		Name:  SlotPlanReviewActions,
		Kind:  slotsapi.KindList,
		Scope: slotsapi.ScopeSession,
	}
}

// ChatNodeSeat is the late-reply node renderer (client/index.ts:396-400).
func ChatNodeSeat() Seat {
	return Seat{
		Name:   SlotChatNode,
		Kind:   slotsapi.KindKeyed,
		Scope:  slotsapi.ScopeSession,
		Key:    ChatNodeKey,
		Locale: Namespace,
	}
}

// Seats returns every seat this package contributes, in registration order.
func Seats() []Seat { return []Seat{ComposerSeat(), PlanReviewActionsSeat(), ChatNodeSeat()} }

// PendingCarrier is owner props that expose the Session pending-interaction
// carrier. The composer chain selector reads exactly that currency on the
// official side (`ComposerChainProps.pendingInteraction`,
// client/index.ts:385-386).
type PendingCarrier interface {
	// PendingInteraction returns the pending carrier, or nil.
	PendingInteraction() any
}

// SelectPendingQuestion is the chain selector of the composer seat: it narrows
// the owner's pending-interaction currency to the question carrier, and
// declines every other pending interaction.
//
// It accepts a bare *PendingQuestion, or owner props implementing
// PendingCarrier.
func SelectPendingQuestion(owner any) (any, bool) {
	switch value := owner.(type) {
	case *PendingQuestion:
		if value == nil {
			return nil, false
		}
		return value, true
	case PendingCarrier:
		card, ok := value.PendingInteraction().(*PendingQuestion)
		if !ok || card == nil {
			return nil, false
		}
		return card, true
	}
	return nil, false
}

// PriorityForKind returns the Session pending-interaction priority of one card
// kind (client/index.ts:371-373): a plan review wins the seat (2) against a
// pending question (1).
func PriorityForKind(kind CardKind) int {
	if kind == KindPlanReview {
		return PriorityPlanReview
	}
	return PriorityQuestion
}

// ComposerRegistration is the ready-to-register options of the composer seat.
// The host sets Component, Inject and Store when it registers; everything this
// package owns is filled in.
func ComposerRegistration() slotsapi.RegisterOptions {
	seat := ComposerSeat()
	return slotsapi.RegisterOptions{
		Name:       seat.Name,
		Select:     SelectPendingQuestion,
		Children:   seat.Children,
		Locale:     seat.Locale,
		Registrant: Registrant,
		Module:     Registrant,
	}
}

// ChatNodeRegistration is the ready-to-register options of the late-reply node
// renderer.
func ChatNodeRegistration() slotsapi.RegisterOptions {
	seat := ChatNodeSeat()
	return slotsapi.RegisterOptions{
		Name:       seat.Name,
		Key:        slotsapi.Ptr(seat.Key),
		Locale:     seat.Locale,
		Registrant: Registrant,
		Module:     Registrant,
	}
}
