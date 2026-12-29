package incident

import (
	"errors"
	"fmt"
)

// maxSnoozeMinutes 限制同一故障累计延时不超过 24 小时，防止故障被无限推迟。
const maxSnoozeMinutes = 24 * 60

var (
	// ErrIllegalTransition 表示当前状态不允许该动作，例如对已关闭故障再认领。
	ErrIllegalTransition = errors.New("illegal transition")
	// ErrInvalidAction 表示动作本身不合法，例如延时时长不是 15/30/60 分钟。
	ErrInvalidAction = errors.New("invalid action")
)

// Incident 是状态机看到的故障快照。Version 用于乐观锁：每次成功操作后加 1。
type Incident struct {
	Status              string
	Version             int
	AssigneeID          string
	SnoozeMinutes       int
	SnoozedTotalMinutes int
}

// Action 是一次人工或 IM 卡片操作。
type Action struct {
	Type            string
	ActorID         string
	DurationMinutes int
	AssigneeID      string
}

// Apply 是故障状态机（state machine）的核心：根据当前状态和动作算出下一状态。
// 合法流转大致是：
//
//	Triggered --ack--> Acknowledged --snooze--> Snoozed
//	Acknowledged --unack--> Triggered
//	Triggered / Acknowledged / Snoozed --resolve--> Resolved
//
// 对 ack / snooze / resolve，如果已经处于目标状态，直接返回原对象，这是幂等（idempotency）：重复点击卡片不会报错。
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

// validSnoozeDuration 只允许 15/30/60 分钟，避免任意时长把升级节奏打乱。
func validSnoozeDuration(minutes int) bool {
	return minutes == 15 || minutes == 30 || minutes == 60
}

// openForReassign 表示故障尚未关闭，仍可改派处理人。
func openForReassign(status string) bool {
	return status == "Triggered" || status == "Acknowledged" || status == "Snoozed"
}
