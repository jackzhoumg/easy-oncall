package schedule

import (
	"testing"
	"time"
)

func TestOnCallLayeredPicksNightLayer(t *testing.T) {
	loc := shanghai
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, loc)
	base := Schedule{Rotation: "daily", Participants: []string{"day", "night"}, StartsAt: start}
	layers := []Layer{
		{Name: "白班", Schedule: Schedule{Rotation: "daily", Participants: []string{"alice"}, StartsAt: start}, StartHour: 8, EndHour: 20, WeekdayMask: 127},
		{Name: "夜班", Schedule: Schedule{Rotation: "daily", Participants: []string{"bob"}, StartsAt: start}, StartHour: 20, EndHour: 8, WeekdayMask: 127},
	}
	at := time.Date(2026, 12, 30, 22, 0, 0, 0, loc)
	got, err := OnCallLayered(base, 127, layers, nil, at)
	if err != nil {
		t.Fatal(err)
	}
	if got != "bob" {
		t.Fatalf("got %s", got)
	}
}

func TestOnCallLayeredFallsBackToBaseSchedule(t *testing.T) {
	loc := shanghai
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, loc)
	base := Schedule{Rotation: "daily", Participants: []string{"base"}, StartsAt: start}
	layers := []Layer{
		{Name: "白班", Schedule: Schedule{Rotation: "daily", Participants: []string{"alice"}, StartsAt: start}, StartHour: 9, EndHour: 21, WeekdayMask: 127},
	}
	day := time.Date(2026, 12, 30, 10, 0, 0, 0, loc)
	got, err := OnCallLayered(base, 127, layers, nil, day)
	if err != nil {
		t.Fatal(err)
	}
	if got != "alice" {
		t.Fatalf("day got %s", got)
	}
	night := time.Date(2026, 12, 30, 22, 0, 0, 0, loc)
	got, err = OnCallLayered(base, 127, layers, nil, night)
	if err != nil {
		t.Fatal(err)
	}
	if got != "base" {
		t.Fatalf("night got %s", got)
	}
}

func TestWeekdayMaskBlocksWeekend(t *testing.T) {
	loc := shanghai
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, loc)
	base := Schedule{Rotation: "daily", Participants: []string{"alice"}, StartsAt: start}
	// 2026-12-27 is Sunday. Weekdays Mon-Fri = bits 1-5 = 62.
	sunday := time.Date(2026, 12, 27, 10, 0, 0, 0, loc)
	if _, err := OnCallMasked(base, 62, nil, sunday); err == nil {
		t.Fatal("expected weekend to have no on-call")
	}
	monday := time.Date(2026, 12, 28, 10, 0, 0, 0, loc)
	got, err := OnCallMasked(base, 62, nil, monday)
	if err != nil {
		t.Fatal(err)
	}
	if got != "alice" {
		t.Fatalf("got %s", got)
	}
}
