package tools

import (
	"reflect"
	"testing"
	"time"
)

func TestRoomRouterMentionsThreadsAndDMs(t *testing.T) {
	now := time.Date(2027, 1, 1, 4, 20, 0, 0, time.UTC)
	rr := NewRoomRouter()

	// ParseMentions deduplicates and lowercases.
	if got := ParseMentions("cc @Leader @qa-1 @leader"); !reflect.DeepEqual(got, []string{"leader", "qa-1"}) {
		t.Fatalf("ParseMentions = %v", got)
	}

	root, err := rr.Post("ci", "be-1", "", "", "PR #400 ready for @qa-1 and @leader", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rr.Post("ci", "qa-1", "", root.ID, "checks green @be-1", now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := rr.Post("dm", "leader", "be-1", "", "handoff branch feat/x", now.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}

	thread := rr.Thread(root.ID)
	if len(thread) != 2 || thread[0].ID != root.ID || thread[1].ReplyTo != root.ID {
		t.Fatalf("unexpected thread: %+v", thread)
	}

	beInbox := rr.InboxFor("be-1")
	if len(beInbox) != 2 {
		t.Fatalf("expected 2 inbox items for be-1 (mention + DM), got %+v", beInbox)
	}
}
