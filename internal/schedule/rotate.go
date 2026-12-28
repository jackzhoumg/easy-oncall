package schedule

import (
	"errors"
	"fmt"
	"time"
	_ "time/tzdata"
)

var shanghai = mustLoadShanghai()

func mustLoadShanghai() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}

// Schedule is the rotation configuration used to pick the current on-call user.
type Schedule struct {
	Rotation      string
	IntervalHours int
	Participants  []string
	StartsAt      time.Time
}

// Override replaces the rotated on-call user for a time window.
type Override struct {
	UserID   string
	StartsAt time.Time
	EndsAt   time.Time
}

var (
	errNoParticipants  = errors.New("schedule has no participants")
	errUnknownRotation = errors.New("unknown rotation")
	errInvalidInterval = errors.New("interval_hours must be positive")
	errBeforeSchedule  = errors.New("time is before schedule start")
	errInvalidOverride = errors.New("override window is invalid")
)

// OnCall returns the single primary on-call user for schedule s at time at.
// Overrides covering at take precedence. Rotation is computed in Asia/Shanghai.
func OnCall(s Schedule, overrides []Override, at time.Time) (string, error) {
	if len(s.Participants) == 0 {
		return "", errNoParticipants
	}
	atLocal := at.In(shanghai)
	for i := len(overrides) - 1; i >= 0; i-- {
		ov := overrides[i]
		if ov.UserID == "" || !ov.EndsAt.After(ov.StartsAt) {
			return "", errInvalidOverride
		}
		start := ov.StartsAt.In(shanghai)
		end := ov.EndsAt.In(shanghai)
		if !atLocal.Before(start) && atLocal.Before(end) {
			return ov.UserID, nil
		}
	}

	period, err := rotationPeriod(s)
	if err != nil {
		return "", err
	}
	start := s.StartsAt.In(shanghai)
	if atLocal.Before(start) {
		return "", errBeforeSchedule
	}
	elapsed := atLocal.Sub(start)
	slot := int(elapsed / period)
	idx := slot % len(s.Participants)
	return s.Participants[idx], nil
}

func rotationPeriod(s Schedule) (time.Duration, error) {
	switch s.Rotation {
	case "daily":
		return 24 * time.Hour, nil
	case "weekly":
		return 7 * 24 * time.Hour, nil
	case "hours":
		if s.IntervalHours <= 0 {
			return 0, errInvalidInterval
		}
		return time.Duration(s.IntervalHours) * time.Hour, nil
	default:
		return 0, fmt.Errorf("%w: %s", errUnknownRotation, s.Rotation)
	}
}
