package genui

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// PanelOrder is the durable message sequence, text-block index and fence index.
// It must come from history identity, never viewport position or arrival order.
type PanelOrder [3]int64

type PanelMode string

const (
	PanelReplace PanelMode = "replace"
	PanelAppend  PanelMode = "append"
)

type PanelOperation struct {
	SourceID string     `json:"sourceId"`
	Order    PanelOrder `json:"order"`
	Mode     PanelMode  `json:"mode"`
	Spec     Spec       `json:"spec"`
}

type PanelStatus string

const (
	PanelAccepted   PanelStatus = "accepted"
	PanelIdempotent PanelStatus = "idempotent"
	PanelBlocked    PanelStatus = "blocked"
	PanelOverflow   PanelStatus = "overflow"
	PanelInvalid    PanelStatus = "invalid"
)

type PanelLimits struct {
	MaxNodes    int
	MaxAppends  int
	MaxComputed int
}

var DefaultPanelLimits = PanelLimits{MaxNodes: 200, MaxAppends: 200, MaxComputed: 50}

// PanelValidator checks a delta with PanelAppend (external references may be
// supplied by an earlier source), or a complete document with PanelReplace.
// Hosts may install the shared strict validator without teaching the panel fold
// another expression language or another component schema.
type PanelValidator func(Spec, PanelMode) error

// PanelStore owns a deterministic, session-isolated fold. The source register
// survives a replace dropping old operations, so re-mounting history is harmless.
// Every operation and returned spec is copied: callers cannot change history by
// mutating a Node.Fields map they previously supplied or received.
type PanelStore struct {
	mu        sync.Mutex
	sessions  map[string]*panelSession
	limits    PanelLimits
	validator PanelValidator
}

type panelSession struct {
	baseIdentity  string
	stateIdentity string
	ops           map[string]PanelOperation
	invalid       map[string]string
	seen          map[string]PanelOrder
	overflow      *PanelOperation
	local         *Spec
	localBarrier  int64
	replayBarrier int64
	maxSeenSeq    int64
	snapshot      *Spec
}

type panelFold struct {
	snapshot      *Spec
	stateIdentity string
	kept          map[string]PanelOperation
	invalid       map[string]string
	overflow      *PanelOperation
	maxSeenSeq    int64
}

func NewPanelStore() *PanelStore {
	return &PanelStore{sessions: map[string]*panelSession{}, limits: DefaultPanelLimits}
}

func (s *PanelStore) SetValidator(validator PanelValidator) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.validator = validator
}

// SetLimits takes effect at the next operation, just like the official store.
// Nonpositive members keep their defaults; no eviction changes fold ordering.
func (s *PanelStore) SetLimits(limits PanelLimits) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.limits = limits
	s.defaults()
}

func (s *PanelStore) defaults() {
	if s.sessions == nil {
		s.sessions = map[string]*panelSession{}
	}
	if s.limits.MaxNodes <= 0 {
		s.limits.MaxNodes = DefaultPanelLimits.MaxNodes
	}
	if s.limits.MaxAppends <= 0 {
		s.limits.MaxAppends = DefaultPanelLimits.MaxAppends
	}
	if s.limits.MaxComputed <= 0 {
		s.limits.MaxComputed = DefaultPanelLimits.MaxComputed
	}
}

func newPanelSession() *panelSession {
	return &panelSession{ops: map[string]PanelOperation{}, invalid: map[string]string{}, seen: map[string]PanelOrder{}, localBarrier: -1, replayBarrier: -1, maxSeenSeq: -1}
}

func (s *PanelStore) session(id string) *panelSession {
	s.defaults()
	state := s.sessions[id]
	if state == nil {
		state = newPanelSession()
		s.sessions[id] = state
	}
	return state
}

func (s *PanelStore) validate(spec Spec, mode PanelMode) error {
	if spec.Items == nil && len(spec.Computed) == 0 {
		return errors.New("panel spec.items must be an array")
	}
	if !validate(spec.Items) {
		return errors.New("panel contains an unsupported component")
	}
	if err := ValidateComputedSpec(spec, mode == PanelAppend); err != nil {
		return err
	}
	if s.validator != nil {
		return s.validator(spec, mode)
	}
	return nil
}

func (s *PanelStore) exceeds(spec Spec) bool {
	return CountPanelNodes(spec, s.limits.MaxNodes+1) > s.limits.MaxNodes || len(spec.Computed) > s.limits.MaxComputed
}

func comparePanelOrder(a, b PanelOrder) int {
	for index := range a {
		if a[index] < b[index] {
			return -1
		}
		if a[index] > b[index] {
			return 1
		}
	}
	return 0
}

func panelIdentity(spec Spec) string {
	data, _ := json.Marshal(spec)
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func panelSpecCopy(spec *Spec) *Spec {
	if spec == nil {
		return nil
	}
	copy := clonePanelSpec(*spec)
	return &copy
}

func (s *PanelStore) fold(state *panelSession, extra *PanelOperation) panelFold {
	ops := make([]PanelOperation, 0, len(state.ops)+2)
	for _, op := range state.ops {
		if op.Order[0] > state.localBarrier && op.Order[0] > state.replayBarrier {
			ops = append(ops, op)
		}
	}
	if op := state.overflow; op != nil && op.Order[0] > state.localBarrier && op.Order[0] > state.replayBarrier {
		ops = append(ops, *op)
	}
	if extra != nil {
		ops = append(ops, *extra)
	}
	sort.SliceStable(ops, func(i, j int) bool {
		if order := comparePanelOrder(ops[i].Order, ops[j].Order); order != 0 {
			return order < 0
		}
		// Structural sources normally have different orders; a stable tie-break
		// also protects direct tool publishers from map iteration ordering.
		return ops[i].SourceID < ops[j].SourceID
	})
	checked := make([]error, len(ops))
	start := 0
	for index, op := range ops {
		checked[index] = s.validate(op.Spec, op.Mode)
		if op.Mode == PanelReplace && checked[index] == nil && !s.exceeds(op.Spec) {
			start = index
		}
	}
	result := panelFold{snapshot: state.local, stateIdentity: state.baseIdentity, kept: map[string]PanelOperation{}, invalid: map[string]string{}, maxSeenSeq: state.maxSeenSeq}
	appends := 0
	for index := start; index < len(ops); index++ {
		op := ops[index]
		result.maxSeenSeq = max(result.maxSeenSeq, op.Order[0])
		if err := checked[index]; err != nil {
			result.invalid[op.SourceID] = err.Error()
			continue
		}
		if op.Mode == PanelReplace {
			if s.exceeds(op.Spec) {
				if result.overflow == nil || comparePanelOrder(op.Order, result.overflow.Order) < 0 {
					copy := op
					result.overflow = &copy
				}
				continue
			}
			copy := op.Spec
			result.snapshot = &copy
			result.stateIdentity = panelIdentity(op.Spec)
			result.kept = map[string]PanelOperation{op.SourceID: op}
			result.overflow = nil
			appends = 0
			continue
		}
		merged := MergePanelSpecs(result.snapshot, op.Spec)
		if appends >= s.limits.MaxAppends || s.exceeds(op.Spec) || s.exceeds(merged) {
			if result.overflow == nil || comparePanelOrder(op.Order, result.overflow.Order) < 0 {
				copy := op
				result.overflow = &copy
			}
			continue
		}
		appends++
		result.kept[op.SourceID] = op
		// Keep unresolved append work. A late earlier replace can provide its
		// referenced fields, then the same deterministic fold removes the error.
		if err := s.validate(merged, PanelReplace); err != nil {
			result.invalid[op.SourceID] = err.Error()
			continue
		}
		if result.snapshot == nil {
			result.stateIdentity = panelIdentity(op.Spec)
		}
		result.snapshot = &merged
	}
	return result
}

func commitPanelFold(state *panelSession, result panelFold) {
	state.snapshot, state.stateIdentity = result.snapshot, result.stateIdentity
	state.ops, state.invalid, state.overflow = result.kept, result.invalid, result.overflow
	state.maxSeenSeq = result.maxSeenSeq
	for _, op := range result.kept {
		state.seen[op.SourceID] = op.Order
	}
	if result.overflow != nil {
		state.seen[result.overflow.SourceID] = result.overflow.Order
	}
}

func (s *PanelStore) Apply(sessionID string, op PanelOperation) PanelStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.session(sessionID)
	if sessionID == "" || strings.TrimSpace(op.SourceID) == "" || op.Order[0] < 0 || op.Mode != PanelReplace && op.Mode != PanelAppend {
		return PanelInvalid
	}
	if _, exists := state.seen[op.SourceID]; exists {
		return PanelIdempotent
	}
	if op.Order[0] <= state.localBarrier || op.Order[0] <= state.replayBarrier {
		return PanelBlocked
	}
	if state.overflow != nil && op.Mode == PanelAppend && comparePanelOrder(op.Order, state.overflow.Order) > 0 {
		state.maxSeenSeq = max(state.maxSeenSeq, op.Order[0])
		return PanelBlocked
	}
	op.Spec = clonePanelSpec(op.Spec)
	result := s.fold(state, &op)
	status := PanelAccepted
	if result.overflow != nil && result.overflow.SourceID == op.SourceID {
		status = PanelOverflow
	} else if result.invalid[op.SourceID] != "" {
		status = PanelInvalid
	}
	commitPanelFold(state, result)
	state.seen[op.SourceID] = op.Order
	return status
}

func (s *PanelStore) Snapshot(sessionID string) *Spec {
	s.mu.Lock()
	defer s.mu.Unlock()
	return panelSpecCopy(s.session(sessionID).snapshot)
}

func (s *PanelStore) StateKey(sessionID string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	identity := s.session(sessionID).stateIdentity
	if identity == "" {
		return ""
	}
	return "p:" + sessionID + ":" + identity
}

func (s *PanelStore) OperationOverflow(sessionID, sourceID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	overflow := s.session(sessionID).overflow
	return overflow != nil && overflow.SourceID == sourceID
}

func (s *PanelStore) OperationError(sessionID, sourceID string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.session(sessionID).invalid[sourceID]
}

// SetLocal is an explicit local override/close. Even clearing an already empty
// panel advances the barrier: replaying old history must not resurrect it.
func (s *PanelStore) SetLocal(sessionID string, spec *Spec) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.session(sessionID)
	if spec != nil {
		if err := s.validate(*spec, PanelReplace); err != nil {
			return err
		}
		if s.exceeds(*spec) {
			return fmt.Errorf("panel exceeds %d nodes, %d computed fields", s.limits.MaxNodes, s.limits.MaxComputed)
		}
	}
	state.local = panelSpecCopy(spec)
	state.baseIdentity = ""
	if spec != nil {
		state.baseIdentity = panelIdentity(*spec)
	}
	state.localBarrier = state.maxSeenSeq
	commitPanelFold(state, s.fold(state, nil))
	return nil
}

func (s *PanelStore) ClearSession(sessionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, sessionID)
}

type panelCheckpoint struct {
	StateIdentity string                  `json:"stateIdentity,omitempty"`
	Snapshot      *Spec                   `json:"snapshot"`
	Local         *Spec                   `json:"local"`
	LocalBarrier  int64                   `json:"localBarrier"`
	MaxSeenSeq    int64                   `json:"maxSeenSeq"`
	Pending       *panelPendingCheckpoint `json:"pending,omitempty"`
}

type panelPendingCheckpoint struct {
	Ops           []PanelOperation `json:"ops"`
	Overflow      *PanelOperation  `json:"overflow"`
	ReplayBarrier int64            `json:"replayBarrier"`
	BaseIdentity  string           `json:"baseIdentity"`
}

// Checkpoint persists only the folded base and replay barriers, plus pending
// deltas when earlier history is still needed. No native widget is serialized.
func (s *PanelStore) Checkpoint(sessionID string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.session(sessionID)
	checkpoint := panelCheckpoint{StateIdentity: state.stateIdentity, Snapshot: state.snapshot, Local: state.local, LocalBarrier: state.localBarrier, MaxSeenSeq: state.maxSeenSeq}
	if len(state.invalid) != 0 {
		pending := &panelPendingCheckpoint{Overflow: state.overflow, ReplayBarrier: state.replayBarrier, BaseIdentity: state.baseIdentity}
		for _, op := range state.ops {
			pending.Ops = append(pending.Ops, op)
		}
		sort.Slice(pending.Ops, func(i, j int) bool { return pending.Ops[i].SourceID < pending.Ops[j].SourceID })
		checkpoint.Pending = pending
	}
	return json.Marshal(checkpoint)
}

// Restore hydrates a session independently. Invalid checkpoints leave a fresh
// state so valid history can rebuild it; a valid explicit clear keeps its barrier.
func (s *PanelStore) Restore(sessionID string, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.defaults()
	var saved panelCheckpoint
	if err := json.Unmarshal(data, &saved); err != nil {
		return err
	}
	if saved.LocalBarrier < -1 || saved.MaxSeenSeq < -1 || saved.LocalBarrier > saved.MaxSeenSeq {
		return errors.New("invalid panel checkpoint barriers")
	}
	checked := func(spec *Spec) bool {
		return spec == nil || s.validate(*spec, PanelReplace) == nil && !s.exceeds(*spec)
	}
	if !checked(saved.Snapshot) {
		state := newPanelSession()
		if saved.Local != nil && checked(saved.Local) {
			state.local, state.snapshot = panelSpecCopy(saved.Local), panelSpecCopy(saved.Local)
			state.baseIdentity = panelIdentity(*saved.Local)
			state.stateIdentity = state.baseIdentity
			state.localBarrier, state.replayBarrier, state.maxSeenSeq = saved.LocalBarrier, saved.LocalBarrier, saved.LocalBarrier
		}
		s.sessions[sessionID] = state
		return errors.New("invalid saved panel ignored; valid history can rebuild this session")
	}
	state := newPanelSession()
	state.snapshot, state.local = panelSpecCopy(saved.Snapshot), panelSpecCopy(saved.Snapshot)
	state.localBarrier, state.replayBarrier, state.maxSeenSeq = saved.LocalBarrier, saved.MaxSeenSeq, saved.MaxSeenSeq
	state.baseIdentity = saved.StateIdentity
	if state.snapshot != nil && state.baseIdentity == "" {
		state.baseIdentity = panelIdentity(*state.snapshot)
	}
	state.stateIdentity = state.baseIdentity
	if pending := saved.Pending; pending != nil && checked(saved.Local) && pending.ReplayBarrier >= -1 {
		candidate := newPanelSession()
		candidate.local = panelSpecCopy(saved.Local)
		candidate.localBarrier, candidate.replayBarrier, candidate.maxSeenSeq = saved.LocalBarrier, pending.ReplayBarrier, saved.MaxSeenSeq
		candidate.baseIdentity = pending.BaseIdentity
		valid := true
		for _, op := range pending.Ops {
			if op.SourceID == "" || op.Order[0] < 0 || op.Mode != PanelReplace && op.Mode != PanelAppend || s.validate(op.Spec, op.Mode) != nil {
				valid = false
				break
			}
			candidate.ops[op.SourceID] = op
			candidate.seen[op.SourceID] = op.Order
		}
		if overflow := pending.Overflow; overflow != nil {
			if overflow.SourceID == "" || overflow.Order[0] < 0 || overflow.Mode != PanelReplace && overflow.Mode != PanelAppend || s.validate(overflow.Spec, overflow.Mode) != nil {
				valid = false
			} else {
				candidate.overflow = overflow
			}
		}
		if valid {
			result := s.fold(candidate, nil)
			foldedJSON, _ := json.Marshal(result.snapshot)
			snapshotJSON, _ := json.Marshal(state.snapshot)
			if string(foldedJSON) == string(snapshotJSON) {
				commitPanelFold(candidate, result)
				state = candidate
			}
		}
	}
	s.sessions[sessionID] = state
	return nil
}
