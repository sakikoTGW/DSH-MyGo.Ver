package app

import (
	"encoding/json"
	"fmt"

	"dsh-mygo/internal/features/conversation/workflowui"
	"dsh-mygo/internal/host/dsh"
)

type workflowRunRecord struct {
	state     workflowui.State
	anchorSeq int64
	location  workflowui.Location
	turn      int
}

type workflowRunEventData struct {
	RunID      string                `json:"runId"`
	Name       string                `json:"name"`
	Seq        int                   `json:"seq"`
	Label      string                `json:"label"`
	Phase      *string               `json:"phase"`
	ChildID    string                `json:"childId"`
	Outcome    workflowui.Outcome    `json:"outcome"`
	StopReason workflowui.StopReason `json:"stopReason"`
}

func (t *transcript) applyWorkflowEvent(event sessionEvent) {
	var data workflowRunEventData
	if err := json.Unmarshal(event.Data, &data); err != nil {
		t.projectWorkflowEventError(event, err)
		return
	}
	if data.RunID == "" {
		t.projectWorkflowEventError(event, fmt.Errorf("missing runId"))
		return
	}
	workflowEvent := workflowui.Event{
		Kind: workflowui.EventKind(event.Type), RunID: data.RunID, Name: data.Name,
		Seq: data.Seq, Label: data.Label, Phase: data.Phase, ChildID: data.ChildID,
		Outcome: data.Outcome, StopReason: data.StopReason,
	}
	t.ensureWorkflowRuns()
	record, exists := t.workflowRuns[data.RunID]
	var state *workflowui.State
	if exists {
		state = &record.state
	}
	updated, started, err := workflowui.Apply(state, workflowEvent)
	if err != nil {
		t.projectWorkflowEventError(event, err)
		return
	}
	if !exists && !started {
		return
	}
	if started {
		record = workflowRunRecord{
			state: updated, anchorSeq: valueOrZero(event.Seq), location: t.workflowLocation(),
			turn: t.workflowTurn,
		}
	} else {
		record.state = updated
	}
	t.workflowRuns[data.RunID] = record
	t.projectWorkflowRun(data.RunID, record)
}

func (t *transcript) projectWorkflowRun(id string, record workflowRunRecord) {
	location := record.location
	if record.turn != 0 && t.workflowTurnEnds != nil {
		if end, ok := t.workflowTurnEnds[record.turn]; ok {
			copy := end
			location.TurnEnd = &copy
		}
	}
	projected := workflowui.Project(record.state, location)
	run := workflowRunData{ID: id, Name: projected.Name, Status: workflowRunStatus(projected.Status)}
	for _, phase := range projected.Phases {
		viewPhase := workflowRunPhase{Key: phase.Key, Phase: phase.Phase}
		for _, member := range phase.Members {
			viewPhase.Members = append(viewPhase.Members, workflowRunMember{
				Seq: member.Seq, Label: member.Label, ChildID: member.ChildID,
				Status: workflowRunStatus(member.Status),
			})
		}
		run.Phases = append(run.Phases, viewPhase)
	}
	t.upsert(transcriptMessage{ID: workflowRowID(id), Role: "workflow", Kind: "workflow-run", WorkflowRun: &run})
}

func (t *transcript) applyWorkflowTurnStart(event sessionEvent) {
	var data struct {
		Turn int `json:"turn"`
	}
	if json.Unmarshal(event.Data, &data) != nil || data.Turn <= 0 {
		return
	}
	t.workflowTurn, t.workflowStep = data.Turn, 0
}

func (t *transcript) applyWorkflowStepStart(event sessionEvent) {
	var data struct{ Turn, Step int }
	if json.Unmarshal(event.Data, &data) != nil || data.Step <= 0 {
		return
	}
	if data.Turn > 0 {
		t.workflowTurn = data.Turn
	}
	t.workflowStep = data.Step
}

func (t *transcript) applyWorkflowStepEnd(event sessionEvent) {
	var data struct{ Turn, Step int }
	if json.Unmarshal(event.Data, &data) != nil {
		return
	}
	if data.Turn > 0 && data.Turn != t.workflowTurn {
		return
	}
	if data.Step == 0 || data.Step == t.workflowStep {
		t.workflowStep = 0
	}
}

func (t *transcript) applyWorkflowTurnEnd(event sessionEvent) {
	var data struct {
		Turn   int `json:"turn"`
		Reason struct {
			Kind workflowui.TurnEndReason `json:"kind"`
		} `json:"reason"`
	}
	if json.Unmarshal(event.Data, &data) != nil {
		return
	}
	turn := data.Turn
	if turn == 0 {
		turn = t.workflowTurn
	}
	if turn == 0 {
		return
	}
	if t.workflowTurnEnds == nil {
		t.workflowTurnEnds = make(map[int]workflowui.TurnEnd)
	}
	t.workflowTurnEnds[turn] = workflowui.TurnEnd{Reason: data.Reason.Kind}
	for id, record := range t.workflowRuns {
		if record.turn == turn {
			t.projectWorkflowRun(id, record)
		}
	}
	if t.workflowTurn == turn {
		t.workflowTurn, t.workflowStep = 0, 0
	}
}

func (t *transcript) workflowLocation() workflowui.Location {
	if t.workflowStep > 0 {
		return workflowui.Location{Kind: workflowui.LocationStep}
	}
	if t.workflowTurn > 0 {
		return workflowui.Location{Kind: workflowui.LocationTurn}
	}
	return workflowui.Location{Kind: workflowui.LocationSession}
}

func (t *transcript) ensureWorkflowRuns() {
	if t.workflowRuns == nil {
		t.workflowRuns = make(map[string]workflowRunRecord)
	}
}

func workflowRowID(id string) string { return "workflow-run:" + id }

func valueOrZero(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}

func (t *transcript) projectWorkflowEventError(event sessionEvent, err error) {
	seq := valueOrZero(event.Seq)
	t.upsert(transcriptMessage{
		ID: fmt.Sprintf("workflow-error:%d", seq), Role: "assistant", Kind: "error",
		Label: "工作流事件错误", Text: fmt.Sprintf("%s: %v", event.Type, err),
	})
}

func (t *transcript) projectBridgeError(event dsh.Event) {
	t.ensureInitialized()
	t.bridgeErrors++
	text := "会话事件流中断"
	if event.Error != nil {
		text = firstNonempty(event.Error.Message, event.Error.Code, text)
	}
	if event.Text != "" {
		text = event.Text
	}
	label, code := "事件流错误", ""
	if event.Error != nil && quotaFailure(event.Error.Code) {
		label, code = "运行失败", event.Error.Code
	}
	if _, duplicate := t.lastQuotaFailure(text, code); duplicate {
		return
	}
	t.upsert(transcriptMessage{
		ID: fmt.Sprintf("bridge-error:%d", t.bridgeErrors), Role: "assistant", Kind: "error",
		Label: label, Text: text, ErrorCode: code,
	})
}
