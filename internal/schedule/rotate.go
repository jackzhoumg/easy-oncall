package schedule

import (
	"errors"
	"fmt"
	"time"
	_ "time/tzdata"
)

// shanghai 是值班计算使用的时区。空白导入 time/tzdata，保证精简容器里也能加载 Asia/Shanghai。
var shanghai = mustLoadShanghai()

// mustLoadShanghai 加载 Asia/Shanghai。精简容器缺时区数据时，回退到固定 UTC+8。
func mustLoadShanghai() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}

// Schedule is the rotation configuration used to pick the current on-call user.
// Schedule 描述一轮值班：轮换方式、参与人顺序、起始时间。
type Schedule struct {
	Rotation      string
	IntervalHours int
	Participants  []string
	StartsAt      time.Time
}

// Override replaces the rotated on-call user for a time window.
// Override 是临时换班：在 [StartsAt, EndsAt) 窗口内覆盖轮换结果。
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
// OnCall 计算某一时刻的主值班人。
// 先从后往前检查 override，命中则直接返回；否则按“已过去的周期数 % 人数”取参与人。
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

// rotationPeriod 把 daily / weekly / hours 转成一个班次的时长。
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
