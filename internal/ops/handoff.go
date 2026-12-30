package ops

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/schedule"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

// TickHandoffs 在值班人变化后给群渠道发一条交接提醒。第一次扫描只记下当前值班人，避免启动时误报。
func (w *Watcher) TickHandoffs(ctx context.Context) error {
	rows, err := w.queries.ListHandoffSchedules(ctx)
	if err != nil {
		return err
	}
	now := w.now()
	for _, row := range rows {
		userID, err := w.currentOnCall(ctx, row, now)
		if err != nil || userID == "" {
			continue
		}
		if !row.LastHandoffNotifiedAt.Valid {
			if err := w.markHandoff(ctx, row.ID, now); err != nil {
				return err
			}
			continue
		}
		prevID, prevErr := w.currentOnCall(ctx, row, row.LastHandoffNotifiedAt.Time)
		if prevErr == nil && prevID == userID {
			continue
		}
		name := userID
		if parsed, parseErr := parseUUID(userID); parseErr == nil {
			if user, userErr := w.queries.GetUserByID(ctx, parsed); userErr == nil {
				name = user.DisplayName
			}
		}
		text := fmt.Sprintf("排班 %s 已交接，当前值班人：%s", row.Name, name)
		if w.notifier != nil {
			if err := w.notifier.SendHandoff(ctx, text); err != nil {
				return err
			}
		}
		if err := w.markHandoff(ctx, row.ID, now); err != nil {
			return err
		}
	}
	return nil
}

func (w *Watcher) currentOnCall(ctx context.Context, row sqlc.Schedule, at time.Time) (string, error) {
	layers, err := w.queries.ListScheduleLayers(ctx, row.ID)
	if err != nil {
		return "", err
	}
	overrides, err := w.queries.ListScheduleOverrides(ctx, row.ID)
	if err != nil {
		return "", err
	}
	return schedule.OnCallLayered(toRotateSchedule(row), int(row.WeekdayMask), toRotateLayers(layers), toRotateOverrides(overrides), at)
}

func (w *Watcher) markHandoff(ctx context.Context, id pgtype.UUID, at time.Time) error {
	return w.queries.MarkScheduleHandoffNotified(ctx, sqlc.MarkScheduleHandoffNotifiedParams{
		ID:                    id,
		LastHandoffNotifiedAt: pgtype.Timestamptz{Time: at, Valid: true},
	})
}

func toRotateSchedule(row sqlc.Schedule) schedule.Schedule {
	hours := 0
	if row.IntervalHours.Valid {
		hours = int(row.IntervalHours.Int32)
	}
	return schedule.Schedule{
		Rotation:      row.Rotation,
		IntervalHours: hours,
		Participants:  uuidStrings(row.Participants),
		StartsAt:      row.StartsAt.Time,
	}
}

func toRotateLayers(rows []sqlc.ScheduleLayer) []schedule.Layer {
	out := make([]schedule.Layer, 0, len(rows))
	for _, row := range rows {
		item := schedule.Schedule{
			Rotation:     row.Rotation,
			Participants: uuidStrings(row.Participants),
			StartsAt:     row.StartsAt.Time,
		}
		if row.IntervalHours.Valid {
			item.IntervalHours = int(row.IntervalHours.Int32)
		}
		out = append(out, schedule.Layer{
			Name:        row.Name,
			Schedule:    item,
			StartHour:   int(row.StartHour),
			EndHour:     int(row.EndHour),
			WeekdayMask: int(row.WeekdayMask),
		})
	}
	return out
}

func toRotateOverrides(rows []sqlc.ScheduleOverride) []schedule.Override {
	out := make([]schedule.Override, 0, len(rows))
	for _, row := range rows {
		out = append(out, schedule.Override{
			UserID:   formatUUID(row.UserID),
			StartsAt: row.StartsAt.Time,
			EndsAt:   row.EndsAt.Time,
		})
	}
	return out
}

func uuidStrings(ids []pgtype.UUID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, formatUUID(id))
	}
	return out
}

func parseUUID(raw string) (pgtype.UUID, error) {
	var id pgtype.UUID
	if err := id.Scan(raw); err != nil {
		return pgtype.UUID{}, err
	}
	return id, nil
}
