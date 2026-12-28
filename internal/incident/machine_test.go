package incident

import "testing"

func TestAckAndIllegalResolveFromSuppressed(t *testing.T) {
	inc := Incident{Status: "Triggered", Version: 1}
	next, err := Apply(inc, Action{Type: "ack", ActorID: "u1"})
	if err != nil {
		t.Fatal(err)
	}
	if next.Status != "Acknowledged" || next.Version != 2 {
		t.Fatalf("%+v", next)
	}
	_, err = Apply(Incident{Status: "Suppressed", Version: 1}, Action{Type: "resolve", ActorID: "u1"})
	if err == nil {
		t.Fatal("expected illegal transition")
	}
}

func TestAckSetsAssigneeToActor(t *testing.T) {
	next, err := Apply(Incident{Status: "Triggered", Version: 1}, Action{Type: "ack", ActorID: "u1"})
	if err != nil {
		t.Fatal(err)
	}
	if next.AssigneeID != "u1" {
		t.Fatalf("assignee = %q, want u1", next.AssigneeID)
	}
}

func TestUnackReturnsToTriggered(t *testing.T) {
	next, err := Apply(Incident{Status: "Acknowledged", Version: 2, AssigneeID: "u1"}, Action{Type: "unack", ActorID: "u1"})
	if err != nil {
		t.Fatal(err)
	}
	if next.Status != "Triggered" || next.Version != 3 {
		t.Fatalf("%+v", next)
	}
}

func TestUnackFromTriggeredIsIllegal(t *testing.T) {
	_, err := Apply(Incident{Status: "Triggered", Version: 1}, Action{Type: "unack", ActorID: "u1"})
	if err == nil {
		t.Fatal("expected illegal transition")
	}
}

func TestSnoozeFromAcknowledged(t *testing.T) {
	for _, minutes := range []int{15, 30, 60} {
		next, err := Apply(Incident{Status: "Acknowledged", Version: 2, AssigneeID: "u1"}, Action{
			Type:            "snooze",
			ActorID:         "u1",
			DurationMinutes: minutes,
		})
		if err != nil {
			t.Fatalf("snooze %d: %v", minutes, err)
		}
		if next.Status != "Snoozed" || next.Version != 3 {
			t.Fatalf("snooze %d: %+v", minutes, next)
		}
		if next.SnoozeMinutes != minutes {
			t.Fatalf("snooze minutes = %d, want %d", next.SnoozeMinutes, minutes)
		}
	}
}

func TestSnoozeRejectsInvalidDuration(t *testing.T) {
	_, err := Apply(Incident{Status: "Acknowledged", Version: 2}, Action{
		Type:            "snooze",
		ActorID:         "u1",
		DurationMinutes: 45,
	})
	if err == nil {
		t.Fatal("expected invalid snooze duration")
	}
}

func TestSnoozeFromTriggeredIsIllegal(t *testing.T) {
	_, err := Apply(Incident{Status: "Triggered", Version: 1}, Action{
		Type:            "snooze",
		ActorID:         "u1",
		DurationMinutes: 15,
	})
	if err == nil {
		t.Fatal("expected illegal transition")
	}
}

func TestSnoozeRejectsBeyondTwentyFourHours(t *testing.T) {
	_, err := Apply(Incident{Status: "Acknowledged", Version: 2, SnoozedTotalMinutes: 24 * 60}, Action{
		Type:            "snooze",
		ActorID:         "u1",
		DurationMinutes: 15,
	})
	if err == nil {
		t.Fatal("expected snooze longer than 24 hours to fail")
	}
}

func TestReassignKeepsStatusAndChangesAssignee(t *testing.T) {
	next, err := Apply(Incident{Status: "Acknowledged", Version: 4, AssigneeID: "u1"}, Action{
		Type:       "reassign",
		ActorID:    "u2",
		AssigneeID: "u3",
	})
	if err != nil {
		t.Fatal(err)
	}
	if next.Status != "Acknowledged" || next.AssigneeID != "u3" || next.Version != 5 {
		t.Fatalf("%+v", next)
	}
}

func TestReassignFromResolvedIsIllegal(t *testing.T) {
	_, err := Apply(Incident{Status: "Resolved", Version: 3}, Action{
		Type:       "reassign",
		ActorID:    "u1",
		AssigneeID: "u2",
	})
	if err == nil {
		t.Fatal("expected illegal transition")
	}
}

func TestResolveFromOpenStatuses(t *testing.T) {
	for _, status := range []string{"Triggered", "Acknowledged", "Snoozed"} {
		next, err := Apply(Incident{Status: status, Version: 2}, Action{Type: "resolve", ActorID: "u1"})
		if err != nil {
			t.Fatalf("resolve from %s: %v", status, err)
		}
		if next.Status != "Resolved" || next.Version != 3 {
			t.Fatalf("resolve from %s: %+v", status, next)
		}
	}
}

func TestResolveFromResolvedIsIdempotent(t *testing.T) {
	current := Incident{Status: "Resolved", Version: 3, AssigneeID: "u1"}
	next, err := Apply(current, Action{Type: "resolve", ActorID: "u2"})
	if err != nil {
		t.Fatal(err)
	}
	if next.Status != "Resolved" || next.Version != 3 || next.AssigneeID != "u1" {
		t.Fatalf("%+v", next)
	}
}

func TestAckFromAcknowledgedIsIdempotent(t *testing.T) {
	current := Incident{Status: "Acknowledged", Version: 2, AssigneeID: "u1"}
	next, err := Apply(current, Action{Type: "ack", ActorID: "u2"})
	if err != nil {
		t.Fatal(err)
	}
	if next.Status != "Acknowledged" || next.Version != 2 || next.AssigneeID != "u1" {
		t.Fatalf("%+v", next)
	}
}

func TestSnoozeFromSnoozedIsIdempotent(t *testing.T) {
	current := Incident{Status: "Snoozed", Version: 3, AssigneeID: "u1", SnoozeMinutes: 15, SnoozedTotalMinutes: 15}
	next, err := Apply(current, Action{Type: "snooze", ActorID: "u2", DurationMinutes: 30})
	if err != nil {
		t.Fatal(err)
	}
	if next.Status != "Snoozed" || next.Version != 3 || next.AssigneeID != "u1" || next.SnoozeMinutes != 15 {
		t.Fatalf("%+v", next)
	}
}

func TestUnknownActionIsIllegal(t *testing.T) {
	_, err := Apply(Incident{Status: "Triggered", Version: 1}, Action{Type: "explode", ActorID: "u1"})
	if err == nil {
		t.Fatal("expected illegal action")
	}
}
