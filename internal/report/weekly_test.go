package report

import (
	"testing"
	"time"
)

func TestPreviousWeekUsesShanghaiMondayBoundary(t *testing.T) {
	// 2026-12-29 是周二。上一周应从 12-21 周一 00:00 上海时间，到 12-28 周一 00:00。
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	start, end := PreviousWeek(now)
	wantStart := time.Date(2026, 12, 20, 16, 0, 0, 0, time.UTC) // 上海 12-21 00:00
	wantEnd := time.Date(2026, 12, 27, 16, 0, 0, 0, time.UTC)   // 上海 12-28 00:00
	if !start.Equal(wantStart) || !end.Equal(wantEnd) {
		t.Fatalf("got %s .. %s, want %s .. %s", start, end, wantStart, wantEnd)
	}
}

func TestMaybeGenerateSkipsMondayMorning(t *testing.T) {
	now := time.Date(2026, 12, 28, 0, 30, 0, 0, time.UTC) // 上海周一 08:30
	if err := MaybeGenerate(t.Context(), nil, now); err != nil {
		t.Fatal(err)
	}
}
