package incident

import (
	"errors"
	"fmt"
)

const maxSnoozeMinutes = 24 * 60

var (
	ErrIllegalTransition = errors.New("illegal transition")
	ErrInvalidAction     = errors.New("invalid action")
)

type Incident struct {
	Status              string
	Version             int
	AssigneeID          string
	SnoozeMinutes       int
	SnoozedTotalMinutes int
}

type Action struct {
	Type            string
	ActorID         string
	DurationMinutes int
	AssigneeID      string
}

func Apply(current Incident, action Action) (Incident, error) {
	next := current
	switch action.Type {
	case "ack":
		if current.Status == "Acknowledged" {
			return current, nil
		}
		if current.Status != "Triggered" {
			return Incident{}, ErrIllegalTransition
		}
		next.Status = "Acknowledged"
		next.AssigneeID = action.ActorID
	case "unack":
		if current.Status != "Acknowledged" {
			return Incident{}, ErrIllegalTransition
		}
		next.Status = "Triggered"
		next.AssigneeID = ""
		next.SnoozeMinutes = 0
	case "snooze":
		if current.Status == "Snoozed" {
			return current, nil
		}
		if current.Status != "Acknowledged" {
			return Incident{}, ErrIllegalTransition
		}
		if !validSnoozeDuration(action.DurationMinutes) {
			return Incident{}, fmt.Errorf("%w: snooze duration", ErrInvalidAction)
		}
		if current.SnoozedTotalMinutes+action.DurationMinutes > maxSnoozeMinutes {
			return Incident{}, fmt.Errorf("%w: snooze exceeds 24 hours", ErrInvalidAction)
		}
		next.Status = "Snoozed"
		next.SnoozeMinutes = action.DurationMinutes
		next.SnoozedTotalMinutes = current.SnoozedTotalMinutes + action.DurationMinutes
	case "reassign":
		if !openForReassign(current.Status) {
			return Incident{}, ErrIllegalTransition
		}
		if action.AssigneeID == "" {
			return Incident{}, fmt.Errorf("%w: assignee required", ErrInvalidAction)
		}
		next.AssigneeID = action.AssigneeID
	case "resolve":
		if current.Status == "Resolved" {
			return current, nil
		}
		if current.Status != "Triggered" && current.Status != "Acknowledged" && current.Status != "Snoozed" {
			return Incident{}, ErrIllegalTransition
		}
		next.Status = "Resolved"
		next.SnoozeMinutes = 0
	default:
		return Incident{}, ErrInvalidAction
	}
	next.Version = current.Version + 1
	return next, nil
}

func validSnoozeDuration(minutes int) bool {
	return minutes == 15 || minutes == 30 || minutes == 60
}

func openForReassign(status string) bool {
	return status == "Triggered" || status == "Acknowledged" || status == "Snoozed"
}
