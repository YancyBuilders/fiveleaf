package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"fiveleaf/internal/acp"
	"fiveleaf/internal/agents"
	"fiveleaf/locales"
	sdk "github.com/coder/acp-go-sdk"
	"github.com/egoist/mygo/i18n"
)

func TestAgentInsightsTranscript(test *testing.T) {
	for _, sample := range []struct {
		data     string
		category int
		name     string
	}{
		{`{"payload":{"type":"user_message"}}
{"payload":{"type":"function_call","name":"exec_command","arguments":"{\"cmd\":\"go test\"}"}}
{"payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":8,"cached_input_tokens":3,"output_tokens":2},"total_token_usage":{"total_tokens":10}}}}
{"payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":8,"output_tokens":2},"total_token_usage":{"total_tokens":10}}}}`, 2, "go"},
		{`{"message":{"role":"user"}}
{"message":{"role":"assistant","usage":{"input_tokens":5,"cache_read_input_tokens":3,"output_tokens":2},"content":[{"type":"tool_use","name":"Skill","input":{"skill":"review"}}]}}`, 1, "review"},
		{`{"message":{"role":"user"}}
{"message":{"role":"assistant","usage":{"input":5,"cacheRead":3,"output":2},"content":[{"type":"toolCall","name":"bash","arguments":{"command":"git status"}}]}}`, 2, "git"},
	} {
		path := test.TempDir() + "/session.jsonl"
		if err := os.WriteFile(path, []byte(sample.data), 0600); err != nil {
			test.Fatal(err)
		}
		turns := transcriptTurns(agents.Session{Transcript: path, Updated: time.Now()}, "sample")
		if len(turns) != 1 || turns[0].Tokens != 10 || turns[0].Read != 3 || turns[0].Activity[sample.category][sample.name] != 1 {
			test.Fatalf("unexpected history: %+v", turns)
		}
		history := insightHistory{turns: turns, imported: map[string]usageSnapshot{"sample": {turns: turns}}}
		if len(history.combined()) != 1 {
			test.Fatal("duplicate usage")
		}
	}
}

func TestAgentInsightsAllProviders(test *testing.T) {
	test.Setenv("HOME", test.TempDir())
	test.Setenv("FIVELEAF_DATA_DIR", test.TempDir())
	harness := newHarness(test, false)
	workspace := harness.a
	now := time.Now()
	providers := []string{"Codex", "Claude Code", "Pi", "OMP", "DSH", "OpenCode", "Kimi Code", "Gemini CLI", "Qwen Code", "Custom"}
	var chats []*agentChat
	for index, provider := range providers {
		chat := &agentChat{turn: 1, sessionID: "same-id", connected: &agentProvider{name: provider}, turnStarted: now}
		chat.messages = []*agentMessage{{role: "user", text: "private question"}}
		chat.tools = []*agentTool{{kind: "execute", turn: 1, rawInput: json.RawMessage(`{"command":"git status --private-argument"}`)}}
		chat.contextUsage = &acp.UsageState{Used: 150, Size: 1000, Cost: sdk.Cost{Currency: "USD", Amount: 0.5}}
		workspace.recordInsight(chat, acp.PromptResult{Usage: &sdk.Usage{TotalTokens: 110, OutputTokens: 10, InputTokens: 100 - index, CachedReadTokens: new(index)}}, time.Second)
		chats = append(chats, chat)
	}
	harness.settle()
	data, err := os.ReadFile(workspace.insightPath())
	if err != nil || strings.Contains(string(data), "private") || strings.Contains(string(data), "same-id") {
		test.Fatalf("invalid local metrics file: %v", err)
	}
	turns, err := readInsightTurns(workspace.insightPath())
	if err != nil || len(turns) != len(providers) {
		test.Fatalf("read %d records, error %v", len(turns), err)
	}
	sources := []agents.Session{{Harness: agents.Codex, ID: "same-id", Dir: workspace.root, Updated: now}, {Harness: agents.Claude, ID: "same-id", Dir: workspace.root, Updated: now}}
	report := (insightFilter{}).report(turns, now, chats, sources)
	if report.tokens != 1100 || report.turns != 10 || report.tools != 10 || report.cacheInput != 1000 || report.read != 45 || len(report.sessions) != 10 || report.costs["USD"] != 5 {
		test.Fatalf("wrong cross-provider totals: %+v", report.insightTotals)
	}
	for index, name := range providers {
		filtered := (insightFilter{provider: name}).report(turns, now, chats, sources)
		if filtered.turns != 1 || filtered.read != index || filtered.activity[2]["git"] != 1 || len(filtered.sessions) != 1 || filtered.sessions[0].chat != chats[index] || filtered.days[now.Format(time.DateOnly)].tokens != 110 {
			test.Fatalf("%s leaked other agents: %+v", name, filtered)
		}
		if index < 2 && (filtered.sessions[0].source == nil || filtered.sessions[0].source.Harness != sources[index].Harness) {
			test.Fatalf("wrong source for %s", name)
		}
	}
	workspace.openInsights()
	harness.settle()
	workspace.openInsights()
	harness.settle()
	if len(workspace.insightHistory.turns) != 10 {
		test.Fatal("reopening dashboard counted persisted data twice")
	}
}

func TestAgentInsightsDateAndCost(test *testing.T) {
	test.Setenv("FIVELEAF_DATA_DIR", test.TempDir())
	harness := newHarness(test, false)
	now := time.Date(2026, 12, 14, 0, 1, 0, 0, time.Local)
	chat := &agentChat{sessionID: "same", turn: 1, turnStarted: now.Add(-time.Minute * 2), connected: &agentProvider{name: "Custom CLI"}}
	chat.contextUsage = &acp.UsageState{Used: 500, Size: 1000, Cost: sdk.Cost{Currency: "USD", Amount: 1.25}}
	harness.a.recordInsight(chat, acp.PromptResult{}, 3*time.Minute)
	chat.turnStarted, chat.turn, chat.contextUsage.Cost.Amount = now, 2, 1.75
	chat.tools = []*agentTool{{kind: "read", turn: 2, rawInput: json.RawMessage(`{"file_path":"docs/example/SKILL.md"}`)}}
	harness.a.recordInsight(chat, acp.PromptResult{}, time.Second)
	harness.settle()
	turns := harness.a.insightHistory.turns
	all := (insightFilter{}).report(turns, now, nil, nil)
	if len(all.sessions) != 1 || all.turns != 2 || all.costs["USD"] != 1.75 || len(all.days) != 2 || all.tokens != 0 || all.cacheInput != 0 {
		test.Fatalf("cross-day session: %+v", all)
	}
	for _, filter := range []insightFilter{{period: 3}, {rank: 1, activity: "example"}, {date: "2026-12-14"}} {
		selected := filter.report(turns, now, nil, nil)
		if selected.turns != 1 || selected.costs["USD"] != 0.5 || selected.activity[1]["example"] != 1 {
			test.Fatalf("filter %+v: %+v", filter, selected)
		}
	}
}

func insightFixture(harness *harness) {
	workspace := harness.a
	providers := []string{"Codex", "Claude Code", "DSH", "Pi", "OMP"}
	now := time.Now()
	for index := range 56 {
		if index%6 == 5 {
			continue
		}
		input := 3000 + (index*7213+2273)%36000
		provider := providers[index%len(providers)]
		turn := insightTurn{ID: fmt.Sprint(index), Chat: provider, Provider: provider, Project: "fiveleaf", Model: "Hy4 flash", Start: now.AddDate(0, 0, -index),
			Elapsed: time.Duration(index+1) * time.Minute, Tokens: input + 1700, Input: input, Output: 1700, Thought: 500, Read: input / 3, CacheInput: input, Currency: "USD", Cost: float64(input) / 100000, Used: input, Size: 128000}
		turn.count(0, "Read")
		turn.count(0, "Edit")
		turn.count(0, "Bash")
		turn.count(2, "go")
		turn.count(1, "review")
		workspace.insightHistory.turns = append(workspace.insightHistory.turns, turn)
	}
	workspace.insightHistory.version++
	workspace.openInsights()
}

func TestAgentInsightsDashboard(test *testing.T) {
	previous := i18n.Locale()
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	test.Cleanup(func() { i18n.SetLocaleFunc(func() string { return previous }) })
	test.Setenv("FIVELEAF_DATA_DIR", test.TempDir())
	agentHome(test, test.TempDir())
	harness := newHarness(test, false)
	workspace := harness.a
	workspace.showSessions()
	harness.tt.SetLocale("zh-Hans")
	harness.tt.SetSize(1440, 960)
	harness.settle()
	click := func(label string) {
		test.Helper()
		if err := harness.tt.Click(label); err != nil {
			test.Fatal(err)
		}
		harness.settle()
	}
	click(locales.InsightTitle())
	if !harness.tt.HasText(locales.InsightEmpty()) {
		test.Fatalf("initial dashboard missing: %v", harness.tt.Texts())
	}
	first := workspace.activeTab()
	insightFixture(harness)
	workspace.agent.insightID = "Pi"
	workspace.agent.messages = []*agentMessage{{role: "user", text: "Review greeting"}}
	harness.settle()
	view := first.tool.insights
	if first != workspace.activeTab() || view == nil || !slices.Contains(view.report.providers, "Pi") || !harness.tt.HasText(locales.InsightHeat()) {
		test.Fatal("dashboard tab or providers missing")
	}
	harness.shot("insights-all-agents")
	workspace.window.SidebarClosed = true
	harness.settle()
	choose := func(current, next string) {
		test.Helper()
		click(current)
		if err := harness.tt.ChooseMenuItem(next); err != nil {
			test.Fatal(err, harness.tt.Menu())
		}
		harness.settle()
	}
	choose(locales.SessionsAllAgents(), "Pi")
	choose(locales.InsightWeek(), locales.SessionsToday())
	if view.report.turns != 0 || len(view.report.sessions) != 0 || !harness.tt.HasText(locales.InsightNoActivity()) {
		test.Fatalf("empty Pi day includes other agents: %+v", view.report)
	}
	choose(locales.SessionsToday(), locales.InsightWeek())
	if view.filter.provider != "Pi" || len(view.report.sessions) != 1 || view.report.sessions[0].chat != workspace.agent {
		test.Fatalf("provider selection: %+v", view.filter)
	}
	choose(locales.InsightWeek(), locales.InsightMonth())
	if view.report.turns < 2 {
		test.Fatal("changing range did not refresh selected agent")
	}
	click(locales.InsightSkills())
	if !harness.tt.HasText(fmt.Sprintf("review  ·  %d", view.report.turns)) {
		test.Fatal("skill ranking missing")
	}
	click(locales.AgentContextToolCalls())
	if view.filter.rank != 0 {
		test.Fatal("tool ranking not selected")
	}
	click(locales.InsightCommands())
	click(fmt.Sprintf("go  ·  %d", view.report.turns))
	if view.filter.activity != "go" {
		test.Fatal("command filter not applied")
	}
	click(locales.InsightGroup())
	if !view.filter.grouped {
		test.Fatal("group toggle failed")
	}
	click("Review greeting")
	if workspace.activeTab().tool.chat != workspace.agent {
		test.Fatal("card did not return to the selected chat")
	}
	workspace.openInsights()
	workspace.window.SidebarClosed = true
	harness.tt.SetDark(true)
	harness.tt.SetSize(390, 900)
	harness.settle()
	harness.shot("insights-agent-narrow")
	choose(locales.InsightMonth(), locales.InsightWeek())
	for _, label := range []string{locales.InsightTrend(), locales.InsightHeat(), locales.InsightUsage(), locales.InsightWeek()} {
		bounds, found := harness.tt.Find(label)
		if !found || bounds.X < 0 || bounds.X+bounds.W > 390 {
			test.Fatalf("narrow bounds for %q: %+v", label, bounds)
		}
	}
}
