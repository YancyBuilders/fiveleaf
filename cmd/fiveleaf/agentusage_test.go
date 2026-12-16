package main

import (
	"fmt"
	"math"
	"path/filepath"
	"testing"
	"time"

	"fiveleaf/internal/acp"
	"fiveleaf/internal/settings"
	"fiveleaf/locales"
	sdk "github.com/coder/acp-go-sdk"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

func TestAgentUsageFooterReports(test *testing.T) {
	var usage agentChatUsage
	usage.beginTurn(0)
	usage.record(acp.PromptResult{
		Meta:  map[string]any{"fiveleafGenerationMs": 500.0, "fiveleafSteps": 3.0},
		Usage: &sdk.Usage{InputTokens: 200, OutputTokens: 94, CachedReadTokens: new(700), CachedWriteTokens: new(100), TotalTokens: 1094},
	}, 5*time.Second, 1)
	if usage.total != 1094 || usage.rate != 188 || !usage.generationTime || usage.cacheRead != 700 || usage.cacheInput != 1000 || usage.stepAdjustment != 2 {
		test.Fatalf("first usage = %+v", usage)
	}
	usage.beginTurn(1)
	if usage.rate != 0 || usage.generationTime {
		test.Fatal("a new prompt kept the previous speed")
	}
	usage.record(acp.PromptResult{Usage: &sdk.Usage{InputTokens: 4000, OutputTokens: 200, CachedReadTokens: new(0), TotalTokens: 4200}}, 2*time.Second, 2)
	if usage.total != 5294 || usage.rate != 100 || usage.generationTime || usage.cacheRead != 700 || usage.cacheInput != 5000 {
		test.Fatalf("reported zero cache reads must count toward the weighted rate: %+v", usage)
	}
	usage.beginTurn(2)
	usage.record(acp.PromptResult{Usage: &sdk.Usage{InputTokens: 6, TotalTokens: 6}}, time.Second, 2)
	usage.record(acp.PromptResult{}, time.Second, 2)
	usage.record(acp.PromptResult{Usage: &sdk.Usage{InputTokens: -1, TotalTokens: 100}}, time.Second, 2)
	if usage.total != 5300 || usage.rate != 0 || usage.cacheInput != 5000 {
		test.Fatalf("unreported or invalid usage affected known counts: %+v", usage)
	}
}

func TestAgentUsageFooterAccounting(test *testing.T) {
	for name, report := range map[string]sdk.Usage{
		"disjoint cache":    {InputTokens: 200, OutputTokens: 94, CachedReadTokens: new(700), CachedWriteTokens: new(100), ThoughtTokens: new(50), TotalTokens: 1094},
		"inclusive cache":   {InputTokens: 1000, OutputTokens: 94, CachedReadTokens: new(700), ThoughtTokens: new(50), TotalTokens: 1094},
		"separate thinking": {InputTokens: 200, OutputTokens: 44, CachedReadTokens: new(700), CachedWriteTokens: new(100), ThoughtTokens: new(50), TotalTokens: 1094},
	} {
		test.Run(name, func(test *testing.T) {
			var usage agentChatUsage
			usage.record(acp.PromptResult{Usage: &report}, time.Second, 0)
			if usage.input != 1000 || usage.output != 94 || usage.thought != 50 || usage.cacheHit() != locales.AgentCacheHit("70") {
				test.Fatalf("incorrect usage: %+v", usage)
			}
		})
	}
	var usage agentChatUsage
	report := sdk.Usage{InputTokens: 25, OutputTokens: 5, TotalTokens: 30}
	usage.record(acp.PromptResult{Usage: &report}, time.Second, 0)
	if usage.cacheHit() != locales.AgentCacheUnknown() {
		test.Fatal("missing cache reads appeared as zero")
	}
	report.CachedReadTokens = new(0)
	usage.record(acp.PromptResult{Usage: &report}, time.Second, 0)
	if usage.cacheHit() != locales.AgentCacheHit("0") || usage.cacheInput != 25 {
		test.Fatal("explicit zero cache reads must be visible")
	}
}

func TestAgentUsageFooterAcrossPrompts(test *testing.T) {
	harness, _ := agentRoleHarness(test, "usage-cumulative-prompt")
	connectAgentModelTest(test, harness)
	chat := harness.a.agent
	for turn := 1; turn <= 2; turn++ {
		lifecycleSend(test, harness, "check usage")
		harness.settle()
		total := 91000 * turn
		if chat.usage.total != total || !harness.tt.HasText(agentTokenCount(total)+" tok") || chat.contextUsage == nil || chat.contextUsage.Used != 17234 {
			test.Fatalf("turn %d: usage=%+v context=%+v error=%q texts=%v", turn, chat.usage, chat.contextUsage, chat.err, harness.tt.Texts())
		}
	}
	harness.a.newAgentSession()
	harness.settle()
	if harness.a.agent.usage != (agentChatUsage{}) || harness.tt.HasText("182k tok") {
		test.Fatal("a new chat retained the previous usage")
	}
}

func agentUsageFooterFixture(harness *harness) {
	agentViewFixture(harness)
	harness.a.settings.AgentUsage = "detailed"
	chat := harness.a.agent
	chat.acceptContextUsage(acp.UsageState{Used: 8700, Size: 960000})
	chat.turn = 8
	chat.usage = agentChatUsage{stepAdjustment: 428, total: 137000000, cacheRead: 70000000, cacheInput: 100000000, rate: 188, generationTime: true}
}

func TestAgentUsageFooterLayout(test *testing.T) {
	for _, locale := range []string{"zh-Hans", "en", "ja"} {
		for _, dark := range []bool{false, true} {
			test.Run(fmt.Sprintf("%s/dark=%v", locale, dark), func(test *testing.T) {
				previous := i18n.Locale()
				i18n.SetLocaleFunc(func() string { return locale })
				test.Cleanup(func() { i18n.SetLocaleFunc(func() string { return previous }) })
				harness := newHarness(test, dark)
				agentUsageFooterFixture(harness)
				chat := harness.a.agent
				counts := locales.AgentWorkCounts("8", "428")
				checkCentered := func(first, last ui.Rect) {
					test.Helper()
					box := chat.composeBox.Bounds(harness.a.review.ctx)
					metrics := harness.a.pal.metricsOr()
					left := first.X - (metrics.textSmall + 2 + metrics.pad) - box.X
					right := box.X + box.W - (last.X + last.W)
					if math.Abs(float64(left-right)) > 1 {
						test.Fatalf("usage footer at width %v has unequal margins: left=%v right=%v", box.W, left, right)
					}
				}
				for _, width := range []float32{900, 390, 340, 180, 160} {
					sizeChatWorkspace(harness, width)
					harness.settle()
					box := chat.composeBox.Bounds(harness.a.review.ctx)
					tokens, found := harness.tt.Find("137M tok")
					if !found || tokens.Y < box.Y+box.H || tokens.X < box.X || tokens.X+tokens.W > box.X+box.W || tokens.Y+tokens.H > 760-statusBarH {
						test.Fatalf("width=%v box=%+v tokens=%+v found=%v texts=%v", width, box, tokens, found, harness.tt.Texts())
					}
					if width >= 340 {
						work, found := harness.tt.Find(counts + " · 188 tok/s")
						if !found && width < 900 {
							work, found = harness.tt.Find(counts)
						}
						if !found || work.X < box.X || work.X+work.W >= tokens.X || math.Abs(float64((work.Y+work.H/2)-(tokens.Y+tokens.H/2))) > 0.01 {
							test.Fatalf("width=%v work=%+v tokens=%+v", width, work, tokens)
						}
						checkCentered(work, tokens)
					} else {
						work, visible := harness.tt.Find(locales.AgentSessionStats())
						meter, shown := harness.tt.Find(locales.AgentTokenStats())
						if !visible || !shown || work.X < box.X || work.X+work.W > meter.X || math.Abs(float64(work.X+meter.X+meter.W-2*box.X-box.W)) > 1 {
							test.Fatalf("compact buttons not centered: %+v %+v in %+v", work, meter, box)
						}
					}
					if locale == "zh-Hans" {
						harness.shot(fmt.Sprintf("agent-usage-footer-%v-%v", dark, width))
					}
				}
				sizeChatWorkspace(harness, 900)
				harness.a.settings.AgentUsage = ""
				harness.settle()
				work, workVisible := harness.tt.Find(counts + " · 188 tok/s")
				tokens, tokensVisible := harness.tt.Find("137M tok")
				if !workVisible || !tokensVisible {
					test.Fatalf("compact view hid token speed: %v", harness.tt.Texts())
				}
				checkCentered(work, tokens)
			})
		}
	}
}

func TestAgentUsageFooterClicks(test *testing.T) {
	previous := i18n.Locale()
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	test.Cleanup(func() { i18n.SetLocaleFunc(func() string { return previous }) })
	for _, width := range []float32{900, 340, 160} {
		harness := newHarness(test, false)
		agentUsageFooterFixture(harness)
		sizeChatWorkspace(harness, width)
		chat := harness.a.agent
		chat.usage = agentChatUsage{stepAdjustment: 253, generated: 2707 * time.Second}
		chat.turn = 4
		chat.usage.writtenAt = time.Now()
		chat.usage.firstChunk(chat.usage.writtenAt.Add(7900 * time.Millisecond))
		chat.usage.firstChunk(time.Now())
		chat.usage.record(acp.PromptResult{Usage: &sdk.Usage{InputTokens: 22777508, CachedReadTokens: new(37577408), OutputTokens: 105700, TotalTokens: 60460616}}, time.Second, 0)
		chat.usage.rate, chat.usage.generationTime = 153, true
		chat.tools = []*agentTool{{startedAt: time.Unix(1, 0), finishedAt: time.Unix(1116, 0)}}
		harness.settle()
		click := func(title string) {
			test.Helper()
			if err := harness.tt.Click(title); err != nil {
				test.Fatal(err)
			}
			harness.settle()
		}
		click(locales.AgentSessionStats())
		if chat.usagePanel != "work" || !harness.tt.HasText("≈7.9s") || !harness.tt.HasText("18m35s") || !harness.tt.HasText("45m7s") {
			test.Fatalf("work popup at %v: %q %v", width, chat.usagePanel, harness.tt.Texts())
		}
		harness.shot(fmt.Sprintf("usage-work-%v", width))
		click(locales.AgentTokenStats())
		if chat.usagePanel != "tokens" || !harness.tt.HasText("60,354,916 tok") || harness.tt.HasText(locales.InsightCache()) || harness.tt.HasText(locales.AgentUsageCacheRead()) || harness.tt.HasText(locales.AgentUsageCacheWrite()) || harness.tt.HasText("≈7.9s") {
			test.Fatalf("token popup at %v: %q %v", width, chat.usagePanel, harness.tt.Texts())
		}
		harness.shot(fmt.Sprintf("usage-tokens-%v", width))
		click(locales.AgentTokenStats())
		if chat.usagePanel != "" {
			test.Fatal("second click kept panel open")
		}
		click(locales.AgentSessionStats())
		harness.key(0, ui.KeyEscape)
		harness.settle()
		if chat.usagePanel != "" {
			test.Fatal("escape kept panel open")
		}
		click(locales.AgentTokenStats())
		harness.tt.ClickAt(45, 160)
		harness.settle()
		if chat.usagePanel != "" {
			test.Fatal("outside click kept panel open")
		}
	}
}

func agentUsageUpdate(session string, used, size int) acp.Update {
	var update acp.Update
	copyAgentJSON(map[string]any{
		"sessionId": session,
		"update": map[string]any{
			"sessionUpdate": "usage_update", "used": used, "size": size,
		},
	}, &update)
	return update
}

func assertAgentContextDetails(hs *harness, used, size int) {
	hs.t.Helper()
	if !hs.tt.HasText(locales.AgentContextCapacity(agentTokenCount(size))) {
		hs.t.Fatal("the context bar lost the reported capacity")
	}
	if err := hs.tt.Click(locales.AgentContext()); err != nil {
		hs.t.Fatal(err)
	}
	hs.settle()
	percent := agentContextPercentage(acp.UsageState{Used: used, Size: size})
	if !hs.tt.HasText(agentContextTokenCount(used)) || !hs.tt.HasText(locales.AgentContextUsageSummary(agentContextTokenCount(size), percent)) {
		hs.t.Fatal("context details lost the reported usage or percentage")
	}
	hs.tt.Key(0, ui.KeyEscape)
	hs.settle()
}

func TestAgentContextCodexTooltipExplainsReportSemantics(t *testing.T) {
	a := &app{pal: darkPalette().derive(), settings: settings.Default()}
	chat := &agentChat{connected: &agentProvider{config: settings.AgentServer{Command: "npx", Args: []string{"-y", "@agentclientprotocol/codex-acp@2.7.0"}}},
		contextUsage: &acp.UsageState{Used: 25000, Size: 100000}}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Background(a.pal.chrome).Padding(a.pal.metricsOr().inset).Children(func() {
			a.agentContextUsage(c, chat)
		})
	}, 400, 100)
	step(tt)
	bounds, found := tt.Find(locales.AgentContext())
	if !found {
		t.Fatal("context bar is missing")
	}
	tt.Move(bounds.X+bounds.W/2, bounds.Y+bounds.H/2)
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText(locales.AgentContextCodexUsageHint()) {
		t.Fatal("Codex context tooltip did not explain the reported value")
	}
}

func TestAgentContextUsageFollowsItsConversation(t *testing.T) {
	hs := newHarness(t, true)
	agentViewFixture(hs)
	a, chat := hs.a, hs.a.agent
	chat.sessionID = "first"
	chat.sessionPrompted = true
	h := agentHandler{app: a, chat: chat, root: a.root, generation: chat.generation}
	hs.settle()
	if !hs.tt.HasText(locales.AgentContextCapacity("—")) {
		t.Fatal("unreported context is not shown as unknown")
	}
	update := func(session string, used, size int) {
		t.Helper()
		h.Update(agentUsageUpdate(session, used, size))
		hs.settle()
	}
	update("first", 0, 1000)
	if chat.contextUsage == nil {
		t.Fatal("a reported zero was confused with unknown context")
	}
	assertAgentContextDetails(hs, 0, 1000)
	update("first", 500, 1000)
	assertAgentContextDetails(hs, 500, 1000)
	for _, invalid := range [][2]int{{-1, 1000}, {1, 0}, {1, -1}} {
		update("first", invalid[0], invalid[1])
	}
	update("other-session", 900, 1000)
	if got := chat.contextUsage; got == nil || *got != (acp.UsageState{Used: 500, Size: 1000}) {
		t.Fatalf("invalid or unrelated usage replaced valid context: %+v", got)
	}
	update("first", 125, 1000)
	if chat.contextUsage.Used != 125 {
		t.Fatal("context usage accumulated instead of replacing the previous occupancy")
	}
	update("first", 1539, 1048576)
	assertAgentContextDetails(hs, 1539, 1048576)
	update("first", 1, 1048576)
	assertAgentContextDetails(hs, 1, 1048576)
	a.settings.AgentServers["other"] = settings.AgentServer{Name: "Other", Command: "other-agent"}
	a.selectAgent("other")
	other := a.agent
	update("first", 250, 1000)
	if chat.contextUsage.Used != 250 || other.contextUsage != nil || !hs.tt.HasText(locales.AgentContextCapacity("—")) {
		t.Fatal("a hidden conversation's usage leaked into the selected chat")
	}
	a.selectAgent("demo")
	a.openAgentPage()
	hs.settle()
	if a.agent != chat {
		t.Fatal("opening the workspace page lost reported context")
	}
	assertAgentContextDetails(hs, 250, 1000)
	a.newFile()
	a.openChatPage(chat)
	hs.settle()
	assertAgentContextDetails(hs, 250, 1000)
	// A queued event from a disconnected process must not restore its usage.
	h.Update(agentUsageUpdate("first", 750, 1000))
	a.disconnectChat(chat)
	hs.settle()
	if chat.contextUsage != nil || !hs.tt.HasText(locales.AgentContextCapacity("—")) {
		t.Fatal("disconnect retained context or accepted a stale process update")
	}
}

func TestAgentContextUsageRejectsStaleSessionsAndProjects(t *testing.T) {
	hs := newHarness(t, true)
	agentViewFixture(hs)
	a, chat := hs.a, hs.a.agent
	chat.sessionID = "old"
	h := agentHandler{app: a, chat: chat, root: a.root, generation: chat.generation}
	h.Update(agentUsageUpdate("old", 500, 1000))
	chat.sessionID = "new"
	hs.settle()
	if chat.contextUsage != nil {
		t.Fatal("a queued usage update from the previous turn reached its new session")
	}
	oldProject := h
	oldProject.root = a.root + "-closed"
	oldProject.Update(agentUsageUpdate("new", 500, 1000))
	hs.settle()
	if chat.contextUsage != nil {
		t.Fatal("a previous project's usage reached the current project")
	}
	h.Update(agentUsageUpdate("new", 250, 1000))
	hs.settle()
	if chat.contextUsage == nil {
		t.Fatal("the active session's usage was ignored")
	}
	a.newAgentSession()
	hs.settle()
	if chat.contextUsage != nil {
		t.Fatal("New Chat retained the previous context occupancy")
	}
}

func TestAgentContextUpdatesKeepDraftSelection(t *testing.T) {
	hs := newHarness(t, true)
	agentViewFixture(hs)
	hs.settle()
	hs.tt.Type("hello world")
	hs.settle()
	for range 5 {
		hs.key(ui.Shift, ui.KeyLeft)
	}
	s := hs.a.agent
	before := s.draftState
	for i, width := range []float32{160, 340, 180, 340} {
		sizeChatWorkspace(hs, width)
		s.acceptContextUsage(acp.UsageState{Used: i * 10000, Size: 1000000})
		hs.settle()
		if s.draftState.id != before.id || s.draftState.selection != before.selection || s.draft != "hello world" || !hs.tt.Focused(locales.AgentDraft()) {
			t.Fatalf("context update changed the draft identity or selection (width=%v): before=%+v after=%+v focused=%v", width, before, s.draftState, hs.tt.Focused(locales.AgentDraft()))
		}
	}
	hs.tt.Type("there")
	hs.settle()
	if s.draft != "hello there" {
		t.Fatalf("typing did not replace the preserved selection: %q", s.draft)
	}
}

func TestAgentContextUsageFitsNarrowViews(t *testing.T) {
	for _, language := range []string{"en", "ja", "zh-Hans"} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/dark=%v", language, dark), func(t *testing.T) {
				before := i18n.Locale()
				i18n.SetLocaleFunc(func() string { return language })
				t.Cleanup(func() { i18n.SetLocaleFunc(func() string { return before }) })
				hs := newHarness(t, dark)
				agentViewFixture(hs)
				hs.a.agent.acceptContextUsage(acp.UsageState{Used: 90000, Size: 100000})
				for _, width := range []float32{340, 180, 160} {
					sizeChatWorkspace(hs, width)
					hs.settle()
					for _, label := range []string{locales.AgentContext(), locales.AgentDraft(), locales.AgentSend()} {
						bounds, found := hs.tt.Find(label)
						if !found || bounds.X < 0 || bounds.X+bounds.W > width+1 || bounds.W <= 0 || bounds.H <= 0 {
							t.Errorf("%q does not fit width %v: %+v (found=%v)", label, width, bounds, found)
						}
					}
					if !hs.tt.HasText(locales.AgentContextCapacity("100k")) || !hs.tt.HasText("90%") {
						t.Fatal("the context bar must show its percentage and capacity")
					}
				}
				sizeChatWorkspace(hs, 340)
				hs.settle()
				hs.shot(fmt.Sprintf("agent-context-%s-dark-%v", language, dark))
				hs.a.agent.acceptContextUsage(acp.UsageState{Used: 125000, Size: 100000})
				hs.settle()
				assertAgentContextDetails(hs, 125000, 100000)
			})
		}
	}
}

func TestAgentContextUsageBar(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := lightPalette().derive()
		if dark {
			p = darkPalette().derive()
		}
		for _, width := range []int{160, 180, 340} {
			for _, tc := range []struct {
				name    string
				usage   *acp.UsageState
				percent string
				fill    float64
				color   ui.Color
			}{
				{name: "unknown"},
				{name: "zero", usage: &acp.UsageState{Used: 0, Size: 100000}, percent: "0", color: p.accent},
				{name: "quarter", usage: &acp.UsageState{Used: 25000, Size: 100000}, percent: "25", fill: 0.25, color: p.accent},
				{name: "below-warning", usage: &acp.UsageState{Used: 84000, Size: 100000}, percent: "84", fill: 0.84, color: p.accent},
				{name: "warning", usage: &acp.UsageState{Used: 85000, Size: 100000}, percent: "85", fill: 0.85, color: p.modifiedFg},
				{name: "below-danger", usage: &acp.UsageState{Used: 94000, Size: 100000}, percent: "94", fill: 0.94, color: p.modifiedFg},
				{name: "danger", usage: &acp.UsageState{Used: 95000, Size: 100000}, percent: "95", fill: 0.95, color: p.dangerFg},
				{name: "over-capacity", usage: &acp.UsageState{Used: 125000, Size: 100000}, percent: "125", fill: 1, color: p.dangerFg},
			} {
				t.Run(fmt.Sprintf("dark=%v/width=%d/%s", dark, width, tc.name), func(t *testing.T) {
					a := &app{pal: p, settings: settings.Default()}
					chat := &agentChat{contextUsage: tc.usage}
					capacity, tooltip := "—", locales.AgentContextUnavailable()
					if tc.usage != nil {
						capacity = agentTokenCount(tc.usage.Size)
						tooltip = locales.AgentContextUsage(fmt.Sprint(tc.usage.Used), fmt.Sprint(tc.usage.Size)) + "\n" + locales.AgentContextUsageHint()
					}
					var capacityWidth float32
					tt := ui.NewTester(func(c *ui.Context) {
						capacityWidth, _ = c.MeasureText(0, ui.Span{Text: capacity, Size: p.metricsOr().textSmall, Features: "tnum"})
						ui.Column(c).Fill().Background(p.chrome).Padding(p.metricsOr().inset).Children(func() {
							a.agentContextUsage(c, chat)
						})
					}, width, 100)
					tt.SetDark(dark)
					step(tt)
					bounds, found := tt.Find(locales.AgentContext())
					if !found || bounds.W <= 0 || bounds.H <= 2 || bounds.H > p.metricsOr().row+p.metricsOr().gap {
						t.Fatalf("context bar is missing or not compact: %+v (found=%v)", bounds, found)
					}
					label, found := tt.Find(locales.AgentContextCapacity(capacity))
					if !found || label.W+0.1 < capacityWidth || label.X < bounds.X || label.X+label.W > bounds.X+bounds.W {
						t.Fatalf("context capacity is truncated or escapes its bar: %+v in %+v (text width=%v, found=%v)", label, bounds, capacityWidth, found)
					}
					if tt.HasText(locales.AgentContextPercent(tc.percent)) || tt.HasText(locales.AgentContextUnknown()) {
						t.Fatal("the compact context bar still shows a usage label")
					}
					if tc.usage != nil {
						percentage, found := tt.Find(tc.percent + "%")
						if !found || percentage.X < bounds.X || percentage.X+percentage.W >= label.X {
							t.Fatalf("context percentage escapes its bar or overlaps capacity: percentage=%+v capacity=%+v bounds=%+v", percentage, label, bounds)
						}
					} else if tt.HasText("0%") {
						t.Fatal("unknown context usage must not display zero percent")
					}
					img := tt.Image()
					y := int(math.Ceil(float64(bounds.Y + bounds.H - 2)))
					m := p.metricsOr()
					inset := min(m.radiusCard+m.pad+m.gap/2, bounds.W/2)
					trackStart, trackEnd := float64(bounds.X+inset), float64(bounds.X+bounds.W-inset)
					for x := int(math.Ceil(float64(bounds.X))); x < int(bounds.X+bounds.W); x++ {
						fillEnd := trackStart + (trackEnd-trackStart)*tc.fill
						if tc.fill > 0 && tc.fill < 1 && math.Abs(float64(x)-fillEnd) < 1 {
							continue
						}
						want := p.border
						if float64(x)+0.5 < trackStart || float64(x)+0.5 >= trackEnd {
							want = p.chrome
						} else if float64(x)+0.5 < fillEnd {
							want = tc.color
						}
						pixel := img.RGBAAt(x, y)
						if abs(int(pixel.R)-int(want.R)) > 2 || abs(int(pixel.G)-int(want.G)) > 2 || abs(int(pixel.B)-int(want.B)) > 2 {
							t.Fatalf("context track at (%d,%d) is %v, want %v for %.0f%% occupancy", x, y, pixel, want, tc.fill*100)
						}
					}
					x := int(bounds.X + bounds.W/2)
					for _, y := range []int{int(bounds.Y + bounds.H - 4), int(math.Ceil(float64(bounds.Y + bounds.H)))} {
						pixel := img.RGBAAt(x, y)
						if pixel.R != p.chrome.R || pixel.G != p.chrome.G || pixel.B != p.chrome.B {
							t.Fatalf("context track paints outside its two-pixel height at (%d,%d): %v", x, y, pixel)
						}
					}
					(&harness{t: t, tt: tt}).shot(fmt.Sprintf("agent-context-bar-dark-%v-width-%d-%s", dark, width, tc.name))
					tt.Move(bounds.X+bounds.W/2, bounds.Y+bounds.H/2)
					tt.Advance(time.Second)
					tt.Frame()
					if !tt.HasText(tooltip) {
						t.Fatalf("context tooltip lost the exact occupancy or availability hint: %q", tooltip)
					}
				})
			}
		}
	}
}

func TestAgentContextUsageFollowsCompletedTurnReports(t *testing.T) {
	for _, tc := range []struct {
		scenario string
		used     int
	}{
		{scenario: "pi-usage-after-reply", used: 17234},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			hs, _ := agentRoleHarness(t, tc.scenario)
			chat := hs.a.agent
			connectAgentModelTest(t, hs)
			hs.settle()
			hs.untilLong("empty pre-request report cleared", func() bool { return chat.contextUsage == nil })
			if chat.contextUsage != nil {
				t.Fatalf("an empty pre-request report appeared as usage: %+v", chat.contextUsage)
			}
			if !hs.tt.HasText(locales.AgentContextCapacity("—")) || hs.tt.HasText("0%") {
				t.Fatal("an empty pre-request report showed a capacity or zero percentage")
			}
			// Let the frame clear a cached zero before the next prompt.
			hs.settle()
			lifecycleSend(t, hs, "report context")
			if chat.err != "" {
				t.Fatal(chat.err)
			}
			want := acp.UsageState{Used: tc.used, Size: 128000}
			if want.Used > 0 {
				hs.untilLong("turn context report", func() bool {
					return chat.contextUsage != nil && *chat.contextUsage == want
				})
			}
			if chat.contextUsage == nil || *chat.contextUsage != want {
				t.Fatalf("turn report = %+v, want %+v", chat.contextUsage, want)
			}
			if !hs.tt.HasText(agentTokenCount(want.Size)) {
				t.Fatal("context capacity is missing after the reply")
			}
		})
	}
}

func TestAgentContextCodexKeepsLatestRequestOccupancy(t *testing.T) {
	hs, _ := agentRoleHarness(t, "usage-cumulative-prompt")
	chat := hs.a.agent
	connectAgentModelTest(t, hs)
	hs.settle()
	lifecycleSend(t, hs, "run a multi-step task")
	if chat.err != "" {
		t.Fatal(chat.err)
	}
	hs.untilLong("latest request occupancy", func() bool {
		return chat.contextUsage != nil && *chat.contextUsage == (acp.UsageState{Used: 17234, Size: 128000})
	})
}

func TestAgentContextPiModelSwitchKeepsReportedWindow(t *testing.T) {
	hs, _ := agentRoleHarness(t, "pi-usage-model")
	chat := hs.a.agent
	connectAgentModelTest(t, hs)
	chooseAgentModelTest(t, hs, "model-b")
	hs.untilLong("Pi context after model change", func() bool {
		return chat.contextUsage != nil && *chat.contextUsage == (acp.UsageState{Used: 12000, Size: 1000000})
	})
	if chat.contextUsage == nil || *chat.contextUsage != (acp.UsageState{Used: 12000, Size: 1000000}) {
		t.Fatalf("Pi context after model change = %+v", chat.contextUsage)
	}
}

func TestAgentContextPiCorrectsMaxTokensReport(t *testing.T) {
	home := t.TempDir()
	writeAgentContextFixture(t, filepath.Join(home, ".pi", "agent", "models.json"), `{"providers":{"magpie":{"models":[{"id":"tencent-tclaude/hy4flash","contextWindow":960000,"maxTokens":64000}]}}}`)
	chat := &agentChat{
		agentTarget:  agentTarget{provider: "pi"},
		connected:    &agentProvider{config: settings.AgentServer{Command: "pi-acp", Protocol: "acp", Env: map[string]string{"HOME": home}}},
		currentModel: "magpie/tencent-tclaude/hy4flash",
		contextUsage: &acp.UsageState{Used: 1200, Size: 64000},
	}
	root := t.TempDir()
	if size, ok := piContextWindow(chat.connected.config, root, chat.currentModel, 64000); !ok || size != 960000 {
		t.Fatalf("Pi maxTokens report was not corrected: %d, %v", size, ok)
	}
}
