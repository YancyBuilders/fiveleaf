package roundtable

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

const (
	GraphHandoff = "handoff"
	GraphRead    = "read"
	GraphMatch   = "match"
	GraphGate    = "gate"
)

type GraphNode struct {
	ID, AgentID, Name, Title string
	Kind                     string
	TurnID                   string
	Stage, Status            string
	Phase, RoleID            string
	Hop                      int
	Start, End               time.Time
	Tools                    []ToolRecord
	MemoryNotes, MemoryTurns int
	PlanStep                 string
	Instance                 string
	Parallel                 bool
	Input, Text              string
	Injection                *Injection
}

type GraphEdge struct {
	From, To, Kind string
}

type Graph struct {
	Nodes []GraphNode
	Edges []GraphEdge
	Order []string
}

func BuildGraph(snapshot Snapshot) Graph {
	return buildGraph(snapshot, false)
}

func BuildInteractionGraph(snapshot Snapshot) Graph {
	snapshot.Plan = nil
	return buildGraph(snapshot, true)
}

func BuildTaskGraph(snapshot Snapshot) Graph {
	return buildGraph(snapshot, true)
}

func buildGraph(snapshot Snapshot, includeTaskRecords bool) Graph {
	var graph Graph
	add := func(message Message) {
		task := message.Task
		if task == nil || message.ID == "" || message.Role != "assistant" && !(includeTaskRecords && message.Role == "task") {
			return
		}
		if !includeTaskRecords && (message.ToolOnly || task.NoAnswer) {
			return
		}
		graph.Nodes = append(graph.Nodes, GraphNode{
			ID: message.ID, AgentID: message.AgentID, Name: message.Name, Title: task.Assignment, TurnID: task.TurnID,
			Kind: GraphHandoff, Stage: task.Stage, Status: task.Status, Phase: task.PlaybookPhase, RoleID: task.RoleID,
			Hop: message.Hop, Start: message.Time, End: task.Finished,
			Tools: slices.Clone(task.Tools), MemoryNotes: task.MemoryNotes, MemoryTurns: task.MemoryTurns,
			PlanStep: task.PlanStep, Instance: task.Instance, Parallel: task.Playbook == PlaybookParallel,
			Input: cmp.Or(snapshot.FullInputs[message.ID], task.Input), Text: message.Text,
			Injection: task.Injection,
		})
	}
	for _, message := range snapshot.Messages {
		add(message)
	}
	if includeTaskRecords {
		for _, message := range snapshot.ParallelTasks {
			add(message)
		}
		addMatchNodes(&graph, snapshot)
		addGateNodes(&graph, snapshot)
	}
	if active := snapshot.ActiveTask; includeTaskRecords && active.ID != "" && !slices.ContainsFunc(graph.Nodes, func(node GraphNode) bool { return node.ID == active.ID }) {
		add(active)
	}
	slices.SortStableFunc(graph.Nodes, func(left, right GraphNode) int {
		if left.Kind == GraphMatch && left.PlanStep != "" && left.PlanStep == right.PlanStep && right.Kind != GraphMatch {
			return -1
		}
		if right.Kind == GraphMatch && right.PlanStep != "" && right.PlanStep == left.PlanStep && left.Kind != GraphMatch {
			return 1
		}
		return left.Start.Compare(right.Start)
	})
	for index, node := range graph.Nodes {
		graph.Order = append(graph.Order, node.ID)
		if index == 0 {
			continue
		}
		previous := graph.Nodes[index-1]
		if node.Parallel || previous.Parallel {
			continue
		}
		startsLegacyTurn := node.TurnID == "" && node.Hop == 1
		if previous.TurnID == node.TurnID && previous.AgentID != node.AgentID && !startsLegacyTurn {
			graph.Edges = append(graph.Edges, GraphEdge{From: previous.ID, To: node.ID, Kind: GraphHandoff})
		}
	}
	return graph
}

func addGateNodes(graph *Graph, snapshot Snapshot) {
	if snapshot.Plan == nil || snapshot.Plan.Quality == nil {
		return
	}
	gate := snapshot.Plan.Quality
	status := Completed
	if !gate.Passed {
		status = Failed
	}
	id := "gate:" + snapshot.Plan.ID
	start := time.Time{}
	if len(snapshot.Messages) != 0 {
		start = snapshot.Messages[len(snapshot.Messages)-1].Time
	}
	graph.Nodes = append(graph.Nodes, GraphNode{
		ID: id, Kind: GraphGate, TurnID: snapshot.Plan.ID, Status: status,
		Title: cmp.Or(gate.Reason, "quality gate"), Start: start, End: start, PlanStep: "gate", Text: gate.Reason,
	})
}

// addMatchNodes records the closed tag query that selected each plan owner.
// Nodes are only emitted for steps that actually used a tag lookup, so a plan
// that names roles directly keeps its original graph shape.
func addMatchNodes(graph *Graph, snapshot Snapshot) {
	if snapshot.Plan == nil {
		return
	}
	for _, step := range snapshot.Plan.Steps {
		if step.Match == nil {
			continue
		}
		id := "match:" + step.ID
		var start time.Time
		for _, message := range snapshot.Messages {
			if message.Task != nil && message.Task.PlanStep == step.ID && (start.IsZero() || message.Time.Before(start)) {
				start = message.Time
			}
		}
		graph.Nodes = append(graph.Nodes, GraphNode{
			ID: id, Kind: GraphMatch, TurnID: snapshot.Plan.ID, Stage: Work, Status: Completed, AgentID: step.Match.Owner,
			Phase: step.Match.Phase, RoleID: step.Match.Owner,
			Title: step.Title, Start: start, End: start,
			Input:    roleMatchQuery(*step.Match),
			Text:     roleMatchCandidates(*step.Match),
			PlanStep: step.ID,
		})
	}
}

// roleMatchQuery is the exact closed-tag query saved with a plan step.
func roleMatchQuery(match RoleMatch) string {
	var values []string
	if match.Match == MatchAny {
		values = append(values, "match=any")
	}
	if match.Phase != "" {
		values = append(values, "phase="+match.Phase)
	}
	if len(match.Capabilities) != 0 {
		values = append(values, "cap="+strings.Join(match.Capabilities, "+"))
	}
	if match.Mode != "" {
		values = append(values, "mode="+match.Mode)
	}
	if match.Stance != "" {
		values = append(values, "stance="+match.Stance)
	}
	return strings.Join(values, " ")
}

func roleMatchCandidates(match RoleMatch) string {
	if len(match.Candidates) == 0 {
		return match.Owner
	}
	return strings.Join(match.Candidates, " → ")
}

func (graph Graph) Handoffs() int {
	count := 0
	for _, edge := range graph.Edges {
		if edge.Kind == GraphHandoff {
			count++
		}
	}
	return count
}

func (graph Graph) MemoryWrites() int {
	count := 0
	for _, node := range graph.Nodes {
		if node.MemoryNotes > 0 {
			count++
		}
	}
	return count
}

func (graph Graph) Elapsed() (time.Duration, bool) {
	if len(graph.Nodes) == 0 {
		return 0, false
	}
	var end time.Time
	for _, node := range graph.Nodes {
		if node.End.IsZero() {
			return 0, false
		}
		if node.End.After(end) {
			end = node.End
		}
	}
	return end.Sub(graph.Nodes[0].Start).Round(100 * time.Millisecond), true
}
