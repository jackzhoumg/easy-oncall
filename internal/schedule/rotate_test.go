package schedule

import (
	"testing"
	"time"
)

func TestWeeklyRotationAndOverride(t *testing.T) {
	start := time.Date(2026, 12, 28, 0, 0, 0, 0, time.FixedZone("CST", 8*3600))
	s := Schedule{
		Rotation:     "weekly",
		Participants: []string{"u1", "u2"},
		StartsAt:     start,
	}
	got, err := OnCall(s, nil, start.Add(8*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got != "u2" {
		t.Fatalf("got %s", got)
	}
	got, err = OnCall(s, []Override{{
		UserID:   "u1",
		StartsAt: start.Add(8 * 24 * time.Hour),
		EndsAt:   start.Add(9 * 24 * time.Hour),
	}}, start.Add(8*24*time.Hour+time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got != "u1" {
		t.Fatalf("override got %s", got)
	}

	next, handoff, err := NextHandoff(s, nil, start.Add(8*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if next != "u1" {
		t.Fatalf("next user %s", next)
	}
	want := start.Add(14 * 24 * time.Hour)
	if !handoff.Equal(want) {
		t.Fatalf("handoff %s want %s", handoff, want)
	}

	ov := Override{
		UserID:   "u1",
		StartsAt: start.Add(8 * 24 * time.Hour),
		EndsAt:   start.Add(9 * 24 * time.Hour),
	}
	next, handoff, err = NextHandoff(s, []Override{ov}, start.Add(8*24*time.Hour+time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if next != "u2" {
		t.Fatalf("after override next %s", next)
	}
	if !handoff.Equal(ov.EndsAt) {
		t.Fatalf("override handoff %s", handoff)
	}
	if CoveringOverride([]Override{ov}, start.Add(8*24*time.Hour+time.Hour)) == nil {
		t.Fatal("expected covering override")
	}
}

func TestDailyRotationEvery24Hours(t *testing.T) {
	start := time.Date(2026, 12, 28, 0, 0, 0, 0, time.FixedZone("CST", 8*3600))
	s := Schedule{
		Rotation:     "daily",
		Participants: []string{"u1", "u2", "u3"},
		StartsAt:     start,
	}
	got, err := OnCall(s, nil, start.Add(23*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got != "u1" {
		t.Fatalf("got %s", got)
	}
	got, err = OnCall(s, nil, start.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got != "u2" {
		t.Fatalf("got %s", got)
	}
	got, err = OnCall(s, nil, start.Add(48*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got != "u3" {
		t.Fatalf("got %s", got)
	}
}

func TestHoursRotationUsesIntervalHours(t *testing.T) {
	start := time.Date(2026, 12, 28, 0, 0, 0, 0, time.FixedZone("CST", 8*3600))
	s := Schedule{
		Rotation:      "hours",
		IntervalHours: 8,
		Participants:  []string{"u1", "u2"},
		StartsAt:      start,
	}
	got, err := OnCall(s, nil, start.Add(7*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got != "u1" {
		t.Fatalf("got %s", got)
	}
	got, err = OnCall(s, nil, start.Add(8*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got != "u2" {
		t.Fatalf("got %s", got)
	}
}

func TestRotationUsesAsiaShanghaiInstant(t *testing.T) {
	start := time.Date(2026, 12, 28, 0, 0, 0, 0, time.FixedZone("CST", 8*3600))
	s := Schedule{
		Rotation:     "daily",
		Participants: []string{"u1", "u2"},
		StartsAt:     start,
	}
	// 23:00 Asia/Shanghai on the start day is still the first 24h slot.
	// The same instant is already 2026-12-28 in UTC, so a UTC-calendar
	// implementation would incorrectly rotate.
	at := time.Date(2026, 12, 28, 15, 0, 0, 0, time.UTC)
	got, err := OnCall(s, nil, at)
	if err != nil {
		t.Fatal(err)
	}
	if got != "u1" {
		t.Fatalf("got %s", got)
	}
}

func TestOverrideBoundaryInclusiveStartExclusiveEnd(t *testing.T) {
	start := time.Date(2026, 12, 28, 0, 0, 0, 0, time.FixedZone("CST", 8*3600))
	s := Schedule{
		Rotation:     "weekly",
		Participants: []string{"u1", "u2"},
		StartsAt:     start,
	}
	ov := []Override{{
		UserID:   "u2",
		StartsAt: start.Add(2 * time.Hour),
		EndsAt:   start.Add(4 * time.Hour),
	}}
	got, err := OnCall(s, ov, start.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got != "u2" {
		t.Fatalf("at override start got %s", got)
	}
	got, err = OnCall(s, ov, start.Add(4*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got != "u1" {
		t.Fatalf("at override end got %s", got)
	}
}

func TestOnCallRejectsEmptyParticipants(t *testing.T) {
	start := time.Date(2026, 12, 28, 0, 0, 0, 0, time.FixedZone("CST", 8*3600))
	_, err := OnCall(Schedule{Rotation: "weekly", StartsAt: start}, nil, start)
	if err == nil {
		t.Fatal("expected error")
	}
}
