package main

import (
	"bufio"
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"fiveleaf/internal/acp"
	"fiveleaf/internal/agents"
	"fiveleaf/internal/bg"
	"fiveleaf/locales"
)

type insightCost struct {
	Session, Currency string
	Amount            float64
}

type insightTurn struct {
	ID, Chat, Source, Project, Provider, Model string
	Start                                      time.Time
	Elapsed                                    time.Duration
	Tokens, Input, Output, Thought             int
	HasThought                                 bool
	Read, Write, CacheInput, Used, Size        int
	Currency                                   string
	Cost                                       float64
	Activity                                   [3]map[string]int
}

type insightHistory struct {
	imported        map[string]usageSnapshot
	scanning        bool
	scanned         int
	turns           []insightTurn
	loading, failed bool
	version         int
}

type insightFilter struct {
	period, order, rank             int
	date, query, activity, provider string
	grouped                         bool
}

type insightTotals struct {
	turns, tools, tokens, cacheInput, read int
	parts                                  [4]int
	cacheUnknown, thoughtUnknown           bool
	duration                               time.Duration
	costs                                  map[string]float64
}

type insightSession struct {
	insightTotals
	key, project, title, provider, model string
	updated                              time.Time
	used, size                           int
	chat                                 *agentChat
	source                               *agents.Session
}

type insightReport struct {
	insightTotals
	days           map[string]*insightTotals
	activity       [3]map[string]int
	sessions       []*insightSession
	providers      []string
	byAgent        map[string]int
	activeSessions int
}

var insightFiles sync.Mutex

func (a *app) insightPath() string {
	if a.settings.Path() == "" && os.Getenv("FIVELEAF_DATA_DIR") == "" && os.Getenv("MAYOI_DATA_DIR") == "" {
		return ""
	}
	return filepath.Join(a.roundtableDataDir(), "agent-insights.jsonl")
}

func insightKey(provider, root, id string) string {
	if id == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(chatAgentKey(provider)+"\x00"+filepath.Clean(root)+"\x00"+id)))
}

func readInsightTurns(path string) ([]insightTurn, error) {
	insightFiles.Lock()
	defer insightFiles.Unlock()
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var turns []insightTurn
	scanner := bufio.NewScanner(file)
	scanner.Buffer(nil, 1<<20)
	for scanner.Scan() {
		var turn insightTurn
		if json.Unmarshal(scanner.Bytes(), &turn) == nil && turn.Chat != "" && turn.ID != "" && !turn.Start.IsZero() && turn.Tokens >= 0 {
			turns = append(turns, turn)
		}
	}
	return turns, scanner.Err()
}

func appendInsightTurn(path string, turn insightTurn) error {
	insightFiles.Lock()
	defer insightFiles.Unlock()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	return errors.Join(json.NewEncoder(file).Encode(turn), file.Close())
}

func (a *app) openInsights() {
	if !agentCapabilityEnabled {
		return
	}
	a.showTool(newToolView(toolAgentInsights))
	history := &a.insightHistory
	path := a.insightPath()
	if history.loading || path == "" {
		return
	}
	history.loading = true
	bg.Go(func() {
		turns, err := readInsightTurns(path)
		a.post(func() {
			history.loading = false
			history.failed = err != nil
			seen := make(map[string]bool, len(history.turns))
			for _, turn := range history.turns {
				seen[turn.ID] = true
			}
			for _, turn := range turns {
				if !seen[turn.ID] {
					history.turns = append(history.turns, turn)
					seen[turn.ID] = true
				}
			}
			history.version++
		})
	})
}

func (turn *insightTurn) count(index int, name string) {
	if name == "" || len(name) > 64 || strings.ContainsAny(name, " \r\n\t=;|&$<>") {
		return
	}
	if turn.Activity[index] == nil {
		turn.Activity[index] = make(map[string]int)
	}
	turn.Activity[index][name]++
}

func (turn *insightTurn) recordTool(tool *agentTool) {
	label := agentToolKindLabel(tool)
	turn.count(0, label)
	var input struct {
		Command, Skill, Name, Path, FilePath string
		File                                 string `json:"file_path"`
	}
	if len(tool.rawInput) < 1<<16 {
		_ = json.Unmarshal(tool.rawInput, &input)
	}
	if label == "Bash" {
		command := input.Command
		if command == "" && tool.targetKind == "command" {
			command = tool.target
		}
		if fields := strings.Fields(command); len(fields) > 0 {
			turn.count(2, filepath.Base(strings.Trim(fields[0], "\"'")))
		}
	}
	if strings.EqualFold(tool.kind, "skill") || strings.EqualFold(tool.title, "skill") {
		turn.count(1, cmp.Or(input.Skill, input.Name))
	} else if path := cmp.Or(input.Path, input.FilePath, input.File, tool.target); label == "Read" && filepath.Base(path) == "SKILL.md" {
		turn.count(1, filepath.Base(filepath.Dir(path)))
	}
}

func (a *app) recordInsight(chat *agentChat, reply acp.PromptResult, duration time.Duration) {
	if !agentCapabilityEnabled || chat.turnStarted.IsZero() {
		return
	}
	if chat.insightID == "" {
		chat.insightID = rand.Text()
	}
	var usage agentChatUsage
	usage.record(reply, duration, 0)
	turn := insightTurn{ID: rand.Text(), Chat: chat.insightID,
		Project: filepath.Base(a.root), Provider: chat.provider, Model: chat.model(), Start: chat.turnStarted,
		Elapsed: duration, Tokens: usage.total, Input: usage.input, Output: usage.output, Thought: usage.thought, HasThought: usage.hasThought,
		Read: usage.cacheRead, Write: usage.written, CacheInput: usage.cacheInput}
	for _, choice := range chat.models {
		if choice.ID == turn.Model {
			turn.Model = agentModelPillLabel(choice, chat.provider)
			break
		}
	}
	if chat.connected != nil && chat.connected.name != "" {
		turn.Provider = chat.connected.name
	}
	turn.Provider = cmp.Or(turn.Provider, chat.roleLabel(), "Agent")
	turn.Source = insightKey(turn.Provider, a.root, chat.sessionID)
	if chat.continuation != nil {
		source := chat.continuation.source
		turn.Source = insightKey(string(source.Harness), source.Dir, source.ID)
	}
	if context := chat.contextUsage; context != nil {
		turn.Used, turn.Size = context.Used, context.Size
		cost := context.Cost
		if cost.Currency != "" {
			turn.Currency, turn.Cost = cost.Currency, cost.Amount
			previous := chat.insightCost
			if previous.Session == chat.sessionID && previous.Currency == cost.Currency && previous.Amount <= cost.Amount {
				turn.Cost -= previous.Amount
			}
			chat.insightCost = insightCost{Session: chat.sessionID, Currency: cost.Currency, Amount: cost.Amount}
		}
	}
	for _, tool := range chat.tools[min(chat.usage.toolStart, len(chat.tools)):] {
		if tool != nil && tool.turn == chat.turn {
			turn.recordTool(tool)
		}
	}
	a.insightHistory.turns = append(a.insightHistory.turns, turn)
	a.insightHistory.version++
	if path := a.insightPath(); path != "" {
		bg.Go(func() {
			if err := appendInsightTurn(path, turn); err != nil {
				a.post(func() { a.insightHistory.failed = true })
			}
		})
	}
}

func (totals *insightTotals) add(turn insightTurn) {
	totals.turns++
	totals.tokens += turn.Tokens
	totals.read += turn.Read
	totals.cacheInput += turn.CacheInput
	totals.duration += turn.Elapsed
	totals.cacheUnknown = totals.cacheUnknown || turn.Input > 0 && turn.CacheInput == 0
	totals.thoughtUnknown = totals.thoughtUnknown || turn.Output > 0 && !turn.HasThought && turn.Thought == 0
	for _, count := range turn.Activity[0] {
		totals.tools += count
	}
	cached := min(turn.Input, turn.Read+turn.Write)
	totals.parts[0] += turn.Input - cached
	totals.parts[1] += cached
	totals.parts[2] += turn.Output - turn.Thought
	totals.parts[3] += turn.Thought
	if turn.Currency != "" {
		if totals.costs == nil {
			totals.costs = make(map[string]float64)
		}
		totals.costs[turn.Currency] += turn.Cost
	}
}

func (totals insightTotals) cost() string {
	var amounts []string
	for _, currency := range slices.Sorted(maps.Keys(totals.costs)) {
		amounts = append(amounts, fmt.Sprintf("%s %.4f", currency, totals.costs[currency]))
	}
	return cmp.Or(strings.Join(amounts, " + "), "—")
}

func (filter insightFilter) report(turns []insightTurn, now time.Time, chats []*agentChat, sources []agents.Session) insightReport {
	report := insightReport{days: make(map[string]*insightTotals)}
	for index := range report.activity {
		report.activity[index] = make(map[string]int)
	}
	byChat := make(map[string]*insightSession)
	bySource := make(map[string]*insightSession)
	providers := make(map[string]bool)
	tracked := make(map[string]bool)
	start := ""
	if days := [...]int{7, 30, 0, 1}[filter.period]; days != 0 {
		start = now.AddDate(0, 0, 1-days).Format(time.DateOnly)
	}
	for _, turn := range turns {
		providers[turn.Provider] = true
		if turn.Source != "" {
			tracked[turn.Source] = true
		}
		if filter.provider != "" && filter.provider != turn.Provider {
			continue
		}
		day := turn.Start.In(now.Location()).Format(time.DateOnly)
		if report.days[day] == nil {
			report.days[day] = &insightTotals{}
		}
		report.days[day].add(turn)
		if filter.date != "" && day != filter.date || filter.date == "" && day < start {
			continue
		}
		for index, names := range turn.Activity {
			for name, count := range names {
				report.activity[index][name] += count
			}
		}
		if filter.activity != "" && turn.Activity[filter.rank][filter.activity] == 0 {
			continue
		}
		report.add(turn)
		if report.byAgent == nil {
			report.byAgent = make(map[string]int)
		}
		report.byAgent[cmp.Or(turn.Provider, "Agent")] += turn.Tokens
		row := byChat[turn.Chat]
		if row == nil {
			report.activeSessions++
			row = &insightSession{key: turn.Chat}
			byChat[turn.Chat] = row
			report.sessions = append(report.sessions, row)
		}
		row.add(turn)
		if turn.Start.After(row.updated) {
			row.updated, row.project, row.provider, row.model = turn.Start, turn.Project, turn.Provider, turn.Model
			if strings.HasPrefix(row.model, "[") {
				var names []string
				if json.Unmarshal([]byte(row.model), &names) == nil && len(names) > 0 {
					row.model = strings.Join(names, "/")
				}
			}
			row.used, row.size = turn.Used, turn.Size
			row.title = cmp.Or(row.provider, locales.AgentThreadTitle()) + " · " + row.updated.Local().Format("01-02 15:04")
		}
		if turn.Source != "" {
			bySource[turn.Source] = row
		}
	}
	for _, source := range sources {
		if source.Harness == meetingHistorySource || source.ID == "" {
			continue
		}
		key := insightKey(string(source.Harness), source.Dir, source.ID)
		row := bySource[key]
		if row == nil {
			if tracked[key] {
				continue
			}
			name := cmp.Or(source.Harness.Name(), string(source.Harness))
			providers[name] = true
			if filter.provider != "" && filter.provider != name {
				continue
			}
			day := source.Updated.In(now.Location()).Format(time.DateOnly)
			if filter.activity != "" || filter.date != "" && day != filter.date || filter.date == "" && day < start {
				continue
			}
			row = &insightSession{key: source.Key(), project: filepath.Base(source.Dir), provider: name, updated: source.Updated}
			report.sessions = append(report.sessions, row)
		}
		if row.source == nil || source.Updated.After(row.source.Updated) {
			row.source, row.title = &source, source.Label()
		}
	}
	report.providers = slices.Sorted(maps.Keys(providers))
	for _, chat := range chats {
		if chat != nil {
			if row := byChat[chat.insightID]; row != nil {
				row.chat, row.title = chat, agentConversationTitle(chat)
			}
		}
	}
	if query := strings.ToLower(strings.TrimSpace(filter.query)); query != "" {
		report.sessions = slices.DeleteFunc(report.sessions, func(row *insightSession) bool {
			return !strings.Contains(strings.ToLower(strings.Join([]string{row.title, row.project, row.provider, row.model}, " ")), query)
		})
	}
	slices.SortStableFunc(report.sessions, func(left, right *insightSession) int {
		if filter.grouped && left.project != right.project {
			return cmp.Compare(left.project, right.project)
		}
		if filter.order == 1 && left.tokens != right.tokens {
			return cmp.Compare(right.tokens, left.tokens)
		}
		if filter.order == 2 && left.used != right.used {
			return cmp.Compare(right.used, left.used)
		}
		return right.updated.Compare(left.updated)
	})
	return report
}
