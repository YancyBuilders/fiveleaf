package main

import (
	"strings"
	"testing"

	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

func TestEditSentTextKeepsHistoryAndDraft(test *testing.T) {
	const original = "Review the sidebar"
	const revised = "Review the sidebar at 390px"
	const draft = "Keep this draft"
	for _, name := range []string{"agent", "group"} {
		test.Run(name, func(test *testing.T) {
			var chat *harness
			var group *roundtableHarness
			var frames, wait func()
			if name == "group" {
				group = newRoundtableHarness(test, nil)
				chat, frames = group.harness, group.frames
				wait = func() { group.until(test, "reply", func() bool { return !group.w.meeting.room.Busy() }) }
				group.mentionMember(test, "Alpha")
			} else {
				chat = agentRosterHarness(test)
				frames = chat.settle
				wait = func() { chat.until("reply", func() bool { return !chat.a.agent.busy }) }
			}
			tester := chat.tt
			if group != nil {
				tester = group.tt
			}
			click := func(label string) {
				test.Helper()
				if err := tester.Click(label); err != nil {
					test.Fatal(err)
				}
				frames()
			}
			if group == nil {
				click(locales.AgentDraft())
			}
			tester.Type(original)
			frames()
			click(locales.AgentSend())
			wait()
			frames()
			click(locales.AgentDraft())
			tester.Type(draft)
			frames()
			open := func() {
				test.Helper()
				bounds, found := tester.Find(original)
				if !found && group != nil {
					bounds, found = tester.Find("@Alpha " + original)
				}
				if !found {
					test.Fatal("missing original message")
				}
				tester.Move(bounds.X+5, bounds.Y+5)
				frames()
				click(locales.AgentEditMessage())
			}
			open()
			tester.Command("selectAll")
			tester.Type("Discard this change")
			frames()
			tester.Key(0, ui.KeyEscape)
			frames()
			open()
			tester.Command("selectAll")
			tester.Type(revised)
			frames()
			tester.Key(ui.Cmd, ui.KeyEnter)
			frames()
			wait()
			frames()
			if group != nil {
				messages := group.w.meeting.room.Snapshot().Messages
				if len(messages) != 4 || messages[3].AgentID != "agent:alpha" || !strings.Contains(messages[0].Text, original) || !strings.Contains(messages[2].Text, revised) || group.w.draft != draft {
					test.Fatalf("messages %+v, draft %q", messages, group.w.draft)
				}
			} else {
				agent := chat.a.agent
				if len(agent.messages) != 4 || agent.messages[0].text != original || agent.messages[2].text != revised || agent.draft != draft {
					test.Fatalf("got %d messages, draft %q", len(agent.messages), agent.draft)
				}
			}
		})
	}
}
