package schedule

import "time"

// Layer 是排班上的一层，例如白班或夜班。小时窗口按 Asia/Shanghai 计算。
type Layer struct {
	Name        string
	Schedule    Schedule
	StartHour   int
	EndHour     int
	WeekdayMask int
}

const allWeekdays = 127

// OnCallMasked 在星期掩码允许的日期上计算值班人。掩码为 0 时视为全周。
func OnCallMasked(s Schedule, weekdayMask int, overrides []Override, at time.Time) (string, error) {
	if !weekdayAllowed(weekdayMask, at) {
		return "", errNoParticipants
	}
	return OnCall(s, overrides, at)
}

// OnCallLayered 先看换班，再按当前小时命中的层计算值班人。没有层、或当前小时没有命中任何层时，退回整张排班。
func OnCallLayered(s Schedule, weekdayMask int, layers []Layer, overrides []Override, at time.Time) (string, error) {
	if CoveringOverride(overrides, at) != nil {
		return OnCall(s, overrides, at)
	}
	if len(layers) == 0 {
		return OnCallMasked(s, weekdayMask, overrides, at)
	}
	layer, ok := matchLayer(layers, at)
	if !ok {
		return OnCallMasked(s, weekdayMask, overrides, at)
	}
	return OnCallMasked(layer.Schedule, layer.WeekdayMask, nil, at)
}

// NextHandoffLayered 找出分层排班下一次换人的时刻。
func NextHandoffLayered(s Schedule, weekdayMask int, layers []Layer, overrides []Override, at time.Time) (string, time.Time, error) {
	current, err := OnCallLayered(s, weekdayMask, layers, overrides, at)
	if err != nil {
		return "", time.Time{}, err
	}
	horizon := at.Add(14 * 24 * time.Hour)
	cursor := at.In(shanghai).Truncate(time.Hour).Add(time.Hour)
	for !cursor.After(horizon) {
		next, nextErr := OnCallLayered(s, weekdayMask, layers, overrides, cursor)
		if nextErr == nil && next != current {
			return next, cursor, nil
		}
		cursor = cursor.Add(time.Hour)
	}
	return NextHandoff(s, overrides, at)
}

func matchLayer(layers []Layer, at time.Time) (Layer, bool) {
	local := at.In(shanghai)
	hour := local.Hour()
	for _, layer := range layers {
		if !weekdayAllowed(layer.WeekdayMask, at) {
			continue
		}
		if hourInWindow(hour, layer.StartHour, layer.EndHour) {
			return layer, true
		}
	}
	return Layer{}, false
}

func weekdayAllowed(mask int, at time.Time) bool {
	if mask <= 0 {
		mask = allWeekdays
	}
	bit := 1 << int(at.In(shanghai).Weekday())
	return mask&bit != 0
}

func hourInWindow(hour, start, end int) bool {
	if start == end {
		return true
	}
	if start < end {
		return hour >= start && hour < end
	}
	return hour >= start || hour < end
}
