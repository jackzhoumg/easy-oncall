package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/store"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

// HandoffNotifier 把换班提醒发到已启用的群机器人。没有渠道时静默跳过。
type HandoffNotifier interface {
	SendHandoff(ctx context.Context, text string) error
}

// Watcher 负责接入长时间无事件、以及排班换班提醒。
type Watcher struct {
	db       *store.DB
	queries  *sqlc.Queries
	now      func() time.Time
	notifier HandoffNotifier
}

func NewWatcher(db *store.DB) *Watcher {
	return &Watcher{db: db, queries: sqlc.New(db), now: func() time.Time { return time.Now().UTC() }}
}

func (w *Watcher) SetNotifier(notifier HandoffNotifier) {
	w.notifier = notifier
}

// TickNoEvents 给超过阈值仍没收到事件的接入开一条故障；恢复收到事件后由接入层关闭故障并清掉标记。
func (w *Watcher) TickNoEvents(ctx context.Context) error {
	rows, err := w.queries.ListWatchedIntegrations(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		last := row.CreatedAt.Time
		if row.LastEventAt.Valid {
			last = row.LastEventAt.Time
		}
		stale := w.now().Sub(last) >= time.Duration(row.NoEventAfterSeconds)*time.Second
		if stale && !row.NoEventOpen {
			if err := w.openNoEvent(ctx, row); err != nil {
				return err
			}
		}
	}
	return nil
}

func (w *Watcher) openNoEvent(ctx context.Context, integration sqlc.Integration) error {
	serviceID := integration.DefaultServiceID
	if !serviceID.Valid {
		svc, err := w.queries.GetServiceByName(ctx, "unrouted")
		if err != nil {
			return err
		}
		serviceID = svc.ID
	}
	now := w.now()
	labels, _ := json.Marshal(map[string]string{"integration": integration.Name, "check": "no_event"})
	tx, err := w.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := w.queries.WithTx(tx)
	alert, err := q.CreateAlert(ctx, sqlc.CreateAlertParams{
		IntegrationID: integration.ID,
		EventID:       pgtype.Text{String: fmt.Sprintf("no-event-%d", now.Unix()), Valid: true},
		Fingerprint:   "no-event:" + formatUUID(integration.ID),
		ServiceID:     serviceID,
		Title:         integration.Name + " 长时间没有收到事件",
		Severity:      "P2",
		Status:        "firing",
		Labels:        labels,
		Annotations:   []byte(`{}`),
		StartsAt:      pgtype.Timestamptz{Time: now, Valid: true},
		LastSeenAt:    pgtype.Timestamptz{Time: now, Valid: true},
	})
	if err != nil {
		return err
	}
	payload, err := json.Marshal(map[string]string{"alert_id": formatUUID(alert.ID)})
	if err != nil {
		return err
	}
	if _, err := q.CreateJob(ctx, sqlc.CreateJobParams{
		Kind:    "process_alert",
		Payload: payload,
		RunAt:   pgtype.Timestamptz{Time: now, Valid: true},
	}); err != nil {
		return err
	}
	if err := q.SetIntegrationNoEventOpen(ctx, sqlc.SetIntegrationNoEventOpenParams{ID: integration.ID, NoEventOpen: true}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func formatUUID(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	b := id.Bytes
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
