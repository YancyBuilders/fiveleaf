package roundtable

import (
	"context"
	"strings"
	"testing"
)

func TestRoundLimitStopsAutomaticDiscussion(t *testing.T) {
	worker := Member{ID: "worker", Name: "Worker", Enabled: true, Adapter: AdapterFunc(func(context.Context, []Message) (Message, error) {
		return Message{Text: "@worker continued"}, nil
	})}
	moderator := Member{ID: ModeratorID, Name: "Moderator", Enabled: true, Adapter: AdapterFunc(func(context.Context, []Message) (Message, error) {
		return Message{Text: "FINAL\nFirst answer"}, nil
	})}
	room := New([]Member{moderator, worker}, Options{MaxHops: 8})
	t.Cleanup(room.Close)
	if err := room.SetRoundLimit(1); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"@worker first", "@worker second"} {
		if err := room.Discuss("topic", text, ""); err != nil {
			t.Fatal(err)
		}
		awaitRoom(t, room, func(snapshot Snapshot) bool { return !snapshot.Busy })
	}
	snapshot := room.Snapshot()
	if snapshot.Error != ErrRoundLimit.Error() {
		t.Fatalf("error = %q, want round limit", snapshot.Error)
	}
}

func TestRoomSettingsPersistAnnouncementAndLimit(t *testing.T) {
	library := Library{dir: t.TempDir(), Project: t.TempDir()}
	group, err := library.CreateWithSettings("Review", "coordinator assigns; QA verifies", 3, []Participant{
		{ID: "agent:worker", Name: "Worker", Provider: "demo"},
	}, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	room, err := library.OpenRoom(group, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(room.Close)
	snapshot := room.Snapshot()
	if snapshot.Announcement != "coordinator assigns; QA verifies" || snapshot.AutoRoundLimit != 3 {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	updated, err := room.SetRoomSettings("new rule", 5)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Announcement != "new rule" || updated.AutoRoundLimit != 5 {
		t.Fatalf("updated = %+v", updated)
	}
}

func TestMeetingAnnouncementReachesRoleBriefs(t *testing.T) {
	library := Library{dir: t.TempDir(), Project: t.TempDir()}
	group, err := library.CreateWithSettings("Review", "implementer does not verify their own change", 3, []Participant{
		{ID: "agent:worker", Name: "Worker", Provider: "demo"},
	}, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	var prompt string
	room, err := library.OpenRoom(group, []Member{{ID: "agent:worker", Name: "Worker", Enabled: true, Adapter: AdapterFunc(func(_ context.Context, messages []Message) (Message, error) {
		prompt = FormatPrompt(messages)
		return Message{Text: "checked"}, nil
	})}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(room.Close)
	if err := room.Discuss("Review", "check the change", "agent:worker"); err != nil {
		t.Fatal(err)
	}
	awaitRoom(t, room, func(snapshot Snapshot) bool { return !snapshot.Busy })
	if !strings.Contains(prompt, "implementer does not verify their own change") {
		t.Fatalf("announcement was not injected: %q", prompt)
	}
}

func TestRoomSnapshotKeepsWelcomeBrief(t *testing.T) {
	library := Library{dir: t.TempDir(), Project: t.TempDir()}
	group, err := library.CreateWithWelcome("Review", "rules", "start here", 3, []Participant{
		{ID: "agent:worker", Name: "Worker", Provider: "demo"},
	}, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	room, err := library.OpenRoom(group, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(room.Close)
	if room.Snapshot().Welcome != "start here" {
		t.Fatalf("welcome = %q", room.Snapshot().Welcome)
	}
}
