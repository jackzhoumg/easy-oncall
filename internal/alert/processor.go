package alert

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/store"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

const (
	// 服务未配置聚合窗口时，默认 5 分钟内同 alertname 并入同一故障。
	defaultAggregateWindow = 300
	// 一分钟内新建故障超过该阈值，后续告警并入“告警风暴”故障。
	stormThreshold   = 20
	stormWindow      = time.Minute
	reopenWindow     = 24 * time.Hour
	stormTitle       = "告警风暴"
	stormFingerprint = "__storm__"
)

// Processor 把一条已入库的告警变成故障（incident）。
// 运维里常见的收敛手段都在这里：静默、按指纹去重、按告警名聚合、风暴合并、24 小时内重开。
type Processor struct {
	db      *store.DB
	queries *sqlc.Queries
	now     func() time.Time
}

// NewProcessor 创建告警收敛处理器。now 默认取 UTC 当前时间，测试可替换。
func NewProcessor(db *store.DB) *Processor {
	return &Processor{
		db:      db,
		queries: sqlc.New(db),
		now:     func() time.Time { return time.Now().UTC() },
	}
}

// Process 是 worker 处理 process_alert 任务时的包级入口。
func Process(ctx context.Context, db *store.DB, alertID string) (string, error) {
	return NewProcessor(db).Process(ctx, alertID)
}

// LiftExpiredSuppressions 是静默到期或删除静默后的包级入口，把不再命中静默的故障解除抑制。
func LiftExpiredSuppressions(ctx context.Context, db *store.DB) error {
	return NewProcessor(db).LiftExpiredSuppressions(ctx)
}

// ApplyActiveSilences 是新建/更新静默后的包级入口，立刻把匹配的打开故障打成 Suppressed。
func ApplyActiveSilences(ctx context.Context, db *store.DB) error {
	return NewProcessor(db).ApplyActiveSilences(ctx)
}

// Process 在事务里处理一条告警，返回关联的故障 ID。
// 先锁住服务行，避免同一服务的并发告警同时创建多条故障。
// 若该告警已经挂到某个故障上，直接返回，这是幂等：worker 重试不会重复建单。
func (p *Processor) Process(ctx context.Context, alertID string) (string, error) {
	id, err := parseUUID(alertID)
	if err != nil {
		return "", err
	}

	tx, err := p.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	q := p.queries.WithTx(tx)

	alert, err := q.GetAlert(ctx, id)
	if err != nil {
		return "", err
	}

	// 锁住服务行，同一服务的并发告警串行收敛，避免同时建出多条故障。
	if _, err := q.LockService(ctx, alert.ServiceID); err != nil {
		return "", err
	}

	// 幂等：这条告警已经挂到故障上，直接返回已有故障 ID。
	if existing, err := q.GetIncidentIDByAlertID(ctx, alert.ID); err == nil {
		if err := tx.Commit(ctx); err != nil {
			return "", err
		}
		return formatUUID(existing), nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}

	now := p.now()
	var incidentID pgtype.UUID
	// firing 走收敛建单；resolved 走恢复关单或标记监控已恢复。
	if alert.Status == "resolved" {
		incidentID, err = p.recover(ctx, q, alert, now)
	} else {
		incidentID, err = p.processFiring(ctx, q, alert, now)
	}
	if err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return formatUUID(incidentID), nil
}

// LiftExpiredSuppressions 扫描仍处于 Suppressed 的故障。
// 若还有 firing 告警，且这些告警已不再命中任何有效静默，就把故障恢复为可通知状态。
func (p *Processor) LiftExpiredSuppressions(ctx context.Context) error {
	now := p.now()
	tx, err := p.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := p.queries.WithTx(tx)

	incidents, err := q.ListSuppressedIncidents(ctx)
	if err != nil {
		return err
	}
	for _, inc := range incidents {
		alerts, err := q.ListAlertsByIncident(ctx, inc.ID)
		if err != nil {
			return err
		}
		var firingAlert pgtype.UUID
		stillSilenced := false
		for _, item := range alerts {
			if item.Status != "firing" {
				continue
			}
			if !firingAlert.Valid {
				firingAlert = item.ID
			}
			silenced, err := p.matchesSilence(ctx, q, item, decodeLabels(item.Labels), now)
			if err != nil {
				return err
			}
			if silenced {
				stillSilenced = true
				break
			}
		}
		if !firingAlert.Valid || stillSilenced {
			continue
		}
		// 状态机：Suppressed → Triggered。并发解除时 RowsAffected 为 0，跳过即可。
		if _, err := q.LiftSuppressedIncident(ctx, sqlc.LiftSuppressedIncidentParams{
			ID:        inc.ID,
			UpdatedAt: pgtype.Timestamptz{Time: now, Valid: true},
		}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			return err
		}
		if err := p.writeEvent(ctx, q, inc.ID, "unsuppressed", firingAlert); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// processFiring 处理 firing 告警，按优先级依次尝试：
// 1. 命中静默 → 抑制
// 2. 同指纹未关闭故障 → 去重挂上
// 3. 聚合窗口内同 alertname → 聚合
// 4. 一分钟内新建故障过多 → 并入告警风暴
// 5. 24 小时内刚关闭的同指纹故障 → 重开
// 6. 否则新建 Triggered 故障
func (p *Processor) processFiring(ctx context.Context, q *sqlc.Queries, alert sqlc.Alert, now time.Time) (pgtype.UUID, error) {
	labels := decodeLabels(alert.Labels)
	alertName := strings.TrimSpace(labels["alertname"])

	// 1. 静默优先：命中 silence 的告警不通知值班人。
	silenced, err := p.matchesSilence(ctx, q, alert, labels, now)
	if err != nil {
		return pgtype.UUID{}, err
	}
	if silenced {
		return p.suppress(ctx, q, alert, alertName, now)
	}

	// 2. 同指纹去重：未关闭故障上挂新告警，而不是再建一张单。
	if inc, err := q.GetOpenIncidentByFingerprint(ctx, sqlc.GetOpenIncidentByFingerprintParams{
		ServiceID:   alert.ServiceID,
		Fingerprint: alert.Fingerprint,
	}); err == nil {
		return p.attach(ctx, q, inc, alert, now, "deduped")
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return pgtype.UUID{}, err
	}

	// 3. 聚合：窗口内同 alertname 并入已有故障，减少值班噪音。
	if alertName != "" {
		svc, err := q.GetService(ctx, alert.ServiceID)
		if err != nil {
			return pgtype.UUID{}, err
		}
		window := svc.AggregateWindowSeconds
		if window <= 0 {
			window = defaultAggregateWindow
		}
		since := now.Add(-time.Duration(window) * time.Second)
		if inc, err := q.GetOpenIncidentByAlertName(ctx, sqlc.GetOpenIncidentByAlertNameParams{
			ServiceID: alert.ServiceID,
			AlertName: pgtype.Text{String: alertName, Valid: true},
			CreatedAt: pgtype.Timestamptz{Time: since, Valid: true},
		}); err == nil {
			return p.attach(ctx, q, inc, alert, now, "aggregated")
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return pgtype.UUID{}, err
		}
	}

	// 4. 告警风暴：短时间新建故障过多时，后续告警并入同一张风暴单。
	recent, err := q.CountRecentIncidentsByService(ctx, sqlc.CountRecentIncidentsByServiceParams{
		ServiceID: alert.ServiceID,
		CreatedAt: pgtype.Timestamptz{Time: now.Add(-stormWindow), Valid: true},
	})
	if err != nil {
		return pgtype.UUID{}, err
	}
	if recent > stormThreshold {
		return p.joinStorm(ctx, q, alert, alertName, now)
	}

	// 5. 重开：24 小时内刚关闭的同指纹故障再次 firing，重开而不是新建。
	if inc, err := q.GetRecentlyResolvedIncidentByFingerprint(ctx, sqlc.GetRecentlyResolvedIncidentByFingerprintParams{
		ServiceID:   alert.ServiceID,
		Fingerprint: alert.Fingerprint,
		ResolvedAt:  pgtype.Timestamptz{Time: now.Add(-reopenWindow), Valid: true},
	}); err == nil {
		return p.reopen(ctx, q, inc, alert, now)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return pgtype.UUID{}, err
	}

	return p.createIncident(ctx, q, alert, alertName, "Triggered", alert.Fingerprint, alert.Title, now, "triggered")
}

// recover 处理 resolved 告警。
// 先把同指纹的 firing 告警标成已恢复。若故障下还有别的 firing 告警，只记事件，不关单。
// Triggered/Suppressed 可自动关闭；已认领或延时中的故障只标记“监控已恢复”，留给人工确认。
func (p *Processor) recover(ctx context.Context, q *sqlc.Queries, alert sqlc.Alert, now time.Time) (pgtype.UUID, error) {
	ts := pgtype.Timestamptz{Time: now, Valid: true}
	if _, err := q.MarkFiringAlertsResolved(ctx, sqlc.MarkFiringAlertsResolvedParams{
		ServiceID:   alert.ServiceID,
		Fingerprint: alert.Fingerprint,
		LastSeenAt:  ts,
	}); err != nil {
		return pgtype.UUID{}, err
	}

	inc, err := q.GetLatestIncidentByFingerprint(ctx, sqlc.GetLatestIncidentByFingerprintParams{
		ServiceID:   alert.ServiceID,
		Fingerprint: alert.Fingerprint,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return pgtype.UUID{}, nil
		}
		return pgtype.UUID{}, err
	}

	if err := q.AttachAlertToIncident(ctx, sqlc.AttachAlertToIncidentParams{
		IncidentID: inc.ID,
		AlertID:    alert.ID,
	}); err != nil {
		return pgtype.UUID{}, err
	}

	alerts, err := q.ListAlertsByIncident(ctx, inc.ID)
	if err != nil {
		return pgtype.UUID{}, err
	}
	for _, item := range alerts {
		if item.Status == "firing" {
			return inc.ID, p.writeEvent(ctx, q, inc.ID, "alert_resolved", alert.ID)
		}
	}

	switch inc.Status {
	case "Triggered", "Suppressed":
		if _, err := q.AutoResolveIncident(ctx, sqlc.AutoResolveIncidentParams{
			ID:         inc.ID,
			ResolvedAt: ts,
		}); err != nil {
			return pgtype.UUID{}, err
		}
		if err := p.writeEvent(ctx, q, inc.ID, "auto_resolved", alert.ID); err != nil {
			return pgtype.UUID{}, err
		}
	case "Acknowledged", "Snoozed":
		if _, err := q.MarkIncidentMonitorRecovered(ctx, sqlc.MarkIncidentMonitorRecoveredParams{
			ID:        inc.ID,
			UpdatedAt: ts,
		}); err != nil {
			return pgtype.UUID{}, err
		}
		if err := p.writeEvent(ctx, q, inc.ID, "monitor_recovered", alert.ID); err != nil {
			return pgtype.UUID{}, err
		}
	}
	return inc.ID, nil
}

// matchesSilence 判断告警是否命中当前有效静默。
// 静默可限定服务，也可全局；matchers 为空表示匹配全部。这与 Alertmanager silence 的思路类似。
func (p *Processor) matchesSilence(ctx context.Context, q *sqlc.Queries, alert sqlc.Alert, labels map[string]string, now time.Time) (bool, error) {
	rows, err := q.ListActiveSilences(ctx, pgtype.Timestamptz{Time: now, Valid: true})
	if err != nil {
		return false, err
	}
	for _, silence := range rows {
		if silence.ServiceID.Valid && silence.ServiceID != alert.ServiceID {
			continue
		}
		if matchersMatch(silence.Matchers, labels, alert) {
			return true, nil
		}
	}
	return false, nil
}

// suppress 处理命中静默的 firing 告警：已有同指纹打开故障则挂上并视情况抑制；否则新建 Suppressed 故障。
func (p *Processor) suppress(ctx context.Context, q *sqlc.Queries, alert sqlc.Alert, alertName string, now time.Time) (pgtype.UUID, error) {
	inc, err := q.GetOpenIncidentByFingerprint(ctx, sqlc.GetOpenIncidentByFingerprintParams{
		ServiceID:   alert.ServiceID,
		Fingerprint: alert.Fingerprint,
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return pgtype.UUID{}, err
	}
	if err == nil {
		if err := q.AttachAlertToIncident(ctx, sqlc.AttachAlertToIncidentParams{
			IncidentID: inc.ID,
			AlertID:    alert.ID,
		}); err != nil {
			return pgtype.UUID{}, err
		}
		if _, err := q.TouchIncidentOccurrence(ctx, sqlc.TouchIncidentOccurrenceParams{
			ID:        inc.ID,
			Title:     alert.Title,
			Severity:  alert.Severity,
			UpdatedAt: pgtype.Timestamptz{Time: now, Valid: true},
		}); err != nil {
			return pgtype.UUID{}, err
		}
		if err := p.writeEvent(ctx, q, inc.ID, "silence_hit", alert.ID); err != nil {
			return pgtype.UUID{}, err
		}
		if err := p.maybeSuppressIncident(ctx, q, inc, alert, now); err != nil {
			return pgtype.UUID{}, err
		}
		return inc.ID, nil
	}
	return p.createIncident(ctx, q, alert, alertName, "Suppressed", alert.Fingerprint, alert.Title, now, "suppressed")
}

// attach 把告警挂到已有故障上，并累加 occurrence。若故障曾被静默、现在已有未静默的 firing 告警，则解除抑制。
func (p *Processor) attach(ctx context.Context, q *sqlc.Queries, inc sqlc.Incident, alert sqlc.Alert, now time.Time, action string) (pgtype.UUID, error) {
	if err := q.AttachAlertToIncident(ctx, sqlc.AttachAlertToIncidentParams{
		IncidentID: inc.ID,
		AlertID:    alert.ID,
	}); err != nil {
		return pgtype.UUID{}, err
	}
	if _, err := q.TouchIncidentOccurrence(ctx, sqlc.TouchIncidentOccurrenceParams{
		ID:        inc.ID,
		Title:     alert.Title,
		Severity:  alert.Severity,
		UpdatedAt: pgtype.Timestamptz{Time: now, Valid: true},
	}); err != nil {
		return pgtype.UUID{}, err
	}
	if inc.Status == "Suppressed" {
		silenced, err := p.anyFiringAlertSilenced(ctx, q, inc.ID, now)
		if err != nil {
			return pgtype.UUID{}, err
		}
		if !silenced {
			if _, err := q.LiftSuppressedIncident(ctx, sqlc.LiftSuppressedIncidentParams{
				ID:        inc.ID,
				UpdatedAt: pgtype.Timestamptz{Time: now, Valid: true},
			}); err != nil {
				if !errors.Is(err, pgx.ErrNoRows) {
					return pgtype.UUID{}, err
				}
			} else if err := p.writeEvent(ctx, q, inc.ID, "unsuppressed", alert.ID); err != nil {
				return pgtype.UUID{}, err
			}
		}
	}
	return inc.ID, p.writeEvent(ctx, q, inc.ID, action, alert.ID)
}

// maybeSuppressIncident 仅当故障仍是 Triggered，且其下所有 firing 告警都命中静默时，才改成 Suppressed。
func (p *Processor) maybeSuppressIncident(ctx context.Context, q *sqlc.Queries, inc sqlc.Incident, alert sqlc.Alert, now time.Time) error {
	if inc.Status != "Triggered" {
		return nil
	}
	allSilenced, err := p.allFiringAlertsSilenced(ctx, q, inc.ID, now)
	if err != nil {
		return err
	}
	if !allSilenced {
		return nil
	}
	if _, err := q.SuppressIncident(ctx, sqlc.SuppressIncidentParams{
		ID:        inc.ID,
		Title:     alert.Title,
		Severity:  alert.Severity,
		UpdatedAt: pgtype.Timestamptz{Time: now, Valid: true},
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	return p.writeEvent(ctx, q, inc.ID, "suppressed", alert.ID)
}

// allFiringAlertsSilenced 要求至少有一条 firing 告警，且全部命中当前有效静默。
func (p *Processor) allFiringAlertsSilenced(ctx context.Context, q *sqlc.Queries, incidentID pgtype.UUID, now time.Time) (bool, error) {
	alerts, err := q.ListAlertsByIncident(ctx, incidentID)
	if err != nil {
		return false, err
	}
	sawFiring := false
	for _, item := range alerts {
		if item.Status != "firing" {
			continue
		}
		sawFiring = true
		silenced, err := p.matchesSilence(ctx, q, item, decodeLabels(item.Labels), now)
		if err != nil {
			return false, err
		}
		if !silenced {
			return false, nil
		}
	}
	return sawFiring, nil
}

// anyFiringAlertSilenced 只要还有一条 firing 告警仍被静默，故障就应继续保持 Suppressed。
func (p *Processor) anyFiringAlertSilenced(ctx context.Context, q *sqlc.Queries, incidentID pgtype.UUID, now time.Time) (bool, error) {
	alerts, err := q.ListAlertsByIncident(ctx, incidentID)
	if err != nil {
		return false, err
	}
	for _, item := range alerts {
		if item.Status != "firing" {
			continue
		}
		silenced, err := p.matchesSilence(ctx, q, item, decodeLabels(item.Labels), now)
		if err != nil {
			return false, err
		}
		if silenced {
			return true, nil
		}
	}
	return false, nil
}

// ApplyActiveSilences 在新建/更新静默后立刻作用到已打开的故障上。
// 只有当故障下所有 firing 告警都被静默时，才会把 Triggered 改成 Suppressed。
func (p *Processor) ApplyActiveSilences(ctx context.Context) error {
	now := p.now()
	tx, err := p.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := p.queries.WithTx(tx)

	incidents, err := q.ListOpenIncidents(ctx)
	if err != nil {
		return err
	}
	for _, inc := range incidents {
		alerts, err := q.ListAlertsByIncident(ctx, inc.ID)
		if err != nil {
			return err
		}
		var hit sqlc.Alert
		matched := false
		for _, item := range alerts {
			if item.Status != "firing" {
				continue
			}
			silenced, err := p.matchesSilence(ctx, q, item, decodeLabels(item.Labels), now)
			if err != nil {
				return err
			}
			if silenced {
				hit = item
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		if err := p.writeEvent(ctx, q, inc.ID, "silence_hit", hit.ID); err != nil {
			return err
		}
		if err := p.maybeSuppressIncident(ctx, q, inc, hit, now); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// joinStorm 把告警并入该服务尚未关闭的风暴故障；没有则新建一条指纹为 __storm__ 的 Triggered 故障。
func (p *Processor) joinStorm(ctx context.Context, q *sqlc.Queries, alert sqlc.Alert, alertName string, now time.Time) (pgtype.UUID, error) {
	inc, err := q.GetOpenStormIncident(ctx, alert.ServiceID)
	if err == nil {
		return p.attach(ctx, q, inc, alert, now, "storm")
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return pgtype.UUID{}, err
	}
	return p.createIncident(ctx, q, alert, alertName, "Triggered", stormFingerprint, stormTitle, now, "storm")
}

// reopen 把 24 小时内刚关闭的同指纹故障重新打开，避免抖动告警反复建新单。
func (p *Processor) reopen(ctx context.Context, q *sqlc.Queries, inc sqlc.Incident, alert sqlc.Alert, now time.Time) (pgtype.UUID, error) {
	if err := q.AttachAlertToIncident(ctx, sqlc.AttachAlertToIncidentParams{
		IncidentID: inc.ID,
		AlertID:    alert.ID,
	}); err != nil {
		return pgtype.UUID{}, err
	}
	if _, err := q.ReopenIncident(ctx, sqlc.ReopenIncidentParams{
		ID:        inc.ID,
		Title:     alert.Title,
		Severity:  alert.Severity,
		UpdatedAt: pgtype.Timestamptz{Time: now, Valid: true},
	}); err != nil {
		return pgtype.UUID{}, err
	}
	return inc.ID, p.writeEvent(ctx, q, inc.ID, "reopened", alert.ID)
}

// createIncident 新建故障、挂上当前告警，并写一条时间线事件（triggered / suppressed / storm）。
func (p *Processor) createIncident(ctx context.Context, q *sqlc.Queries, alert sqlc.Alert, alertName, status, fingerprint, title string, now time.Time, action string) (pgtype.UUID, error) {
	var name pgtype.Text
	if alertName != "" && title != stormTitle {
		name = pgtype.Text{String: alertName, Valid: true}
	}
	ts := pgtype.Timestamptz{Time: now, Valid: true}
	inc, err := q.CreateIncident(ctx, sqlc.CreateIncidentParams{
		ServiceID:       alert.ServiceID,
		Fingerprint:     fingerprint,
		AlertName:       name,
		Title:           title,
		Severity:        alert.Severity,
		Status:          status,
		OccurrenceCount: 1,
		CreatedAt:       ts,
		UpdatedAt:       ts,
	})
	if err != nil {
		return pgtype.UUID{}, err
	}
	if err := q.AttachAlertToIncident(ctx, sqlc.AttachAlertToIncidentParams{
		IncidentID: inc.ID,
		AlertID:    alert.ID,
	}); err != nil {
		return pgtype.UUID{}, err
	}
	return inc.ID, p.writeEvent(ctx, q, inc.ID, action, alert.ID)
}

// writeEvent 以 system 身份追加故障时间线，detail 里带上触发该事件的 alert_id。
func (p *Processor) writeEvent(ctx context.Context, q *sqlc.Queries, incidentID pgtype.UUID, action string, alertID pgtype.UUID) error {
	detail, err := json.Marshal(map[string]string{"alert_id": formatUUID(alertID)})
	if err != nil {
		return err
	}
	_, err = q.CreateIncidentEvent(ctx, sqlc.CreateIncidentEventParams{
		IncidentID: incidentID,
		ActorID:    pgtype.UUID{},
		Source:     "system",
		Action:     action,
		Detail:     detail,
	})
	return err
}

// decodeLabels 把 alerts.labels 的 JSON 解成 map。解码失败时返回空 map，避免整条处理失败。
func decodeLabels(raw []byte) map[string]string {
	labels := map[string]string{}
	if len(raw) == 0 {
		return labels
	}
	_ = json.Unmarshal(raw, &labels)
	if labels == nil {
		return map[string]string{}
	}
	return labels
}

// matchersMatch 要求静默里的每个键值都与告警相等。
// fingerprint / title / severity 不是普通 label，要从告警字段读取。
func matchersMatch(raw []byte, labels map[string]string, alert sqlc.Alert) bool {
	if len(raw) == 0 {
		return true
	}
	var matchers map[string]any
	if err := json.Unmarshal(raw, &matchers); err != nil {
		return false
	}
	for key, want := range matchers {
		got := labels[key]
		switch key {
		case "fingerprint":
			got = alert.Fingerprint
		case "title":
			got = alert.Title
		case "severity":
			got = alert.Severity
		}
		if fmt.Sprint(want) != got {
			return false
		}
	}
	return true
}

// parseUUID 把字符串解析成 pgtype.UUID。
func parseUUID(s string) (pgtype.UUID, error) {
	var id pgtype.UUID
	if err := id.Scan(s); err != nil {
		return pgtype.UUID{}, err
	}
	return id, nil
}

// formatUUID 把 UUID 格式化成带连字符的小写字符串；无效值返回空串。
func formatUUID(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	b := id.Bytes
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
