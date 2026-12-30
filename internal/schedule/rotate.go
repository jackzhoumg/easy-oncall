package schedule

import (
	"errors"
	"fmt"
	"sort"
	"time"
	_ "time/tzdata"
)

// shanghai 是值班计算使用的时区。空白导入 time/tzdata，保证精简容器里也能加载 Asia/Shanghai。
var shanghai = mustLoadShanghai()

// Location 返回值班计算使用的 Asia/Shanghai 时区。
func Location() *time.Location {
	return shanghai
}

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

// CoveringOverride 返回覆盖 at 的最后一条有效换班；没有命中则返回 nil。
// 后写的覆盖优先，和 OnCall 的匹配顺序一致。
func CoveringOverride(overrides []Override, at time.Time) *Override {
	atLocal := at.In(shanghai)
	for i := len(overrides) - 1; i >= 0; i-- {
		ov := overrides[i]
		if ov.UserID == "" || !ov.EndsAt.After(ov.StartsAt) {
			continue
		}
		start := ov.StartsAt.In(shanghai)
		end := ov.EndsAt.In(shanghai)
		if !atLocal.Before(start) && atLocal.Before(end) {
			copy := ov
			return &copy
		}
	}
	return nil
}

// NextHandoff 找出 at 之后第一次换人的时刻，以及接手的值班人。
// 换人点来自轮转边界和覆盖起止。窗口内没人换班时，nextUser 为空、handoffAt 为零值。
func NextHandoff(s Schedule, overrides []Override, at time.Time) (string, time.Time, error) {
	current, err := OnCall(s, overrides, at)
	if err != nil {
		return "", time.Time{}, err
	}
	period, err := rotationPeriod(s)
	if err != nil {
		return "", time.Time{}, err
	}
	horizon := 14 * 24 * time.Hour
	if 2*period > horizon {
		horizon = 2 * period
	}
	until := at.Add(horizon)
	atLocal := at.In(shanghai)
	points := make([]time.Time, 0, 8)

	start := s.StartsAt.In(shanghai)
	if !atLocal.Before(start) {
		elapsed := atLocal.Sub(start)
		slot := int(elapsed / period)
		next := start.Add(time.Duration(slot+1) * period)
		for !next.After(until) {
			points = append(points, next)
			next = next.Add(period)
		}
	}
	for _, ov := range overrides {
		st := ov.StartsAt.In(shanghai)
		en := ov.EndsAt.In(shanghai)
		if st.After(atLocal) && !st.After(until) {
			points = append(points, st)
		}
		if en.After(atLocal) && !en.After(until) {
			points = append(points, en)
		}
	}
	sort.Slice(points, func(i, j int) bool { return points[i].Before(points[j]) })

	var last time.Time
	for _, point := range points {
		if !last.IsZero() && point.Equal(last) {
			continue
		}
		last = point
		next, nextErr := OnCall(s, overrides, point)
		if nextErr != nil {
			continue
		}
		if next != current {
			return next, point, nil
		}
	}
	return "", time.Time{}, nil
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
