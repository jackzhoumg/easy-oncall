package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/store"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

const (
	probeSystemService = "probe-system"
	probeIntegration   = "probe-system"
	probeDownAfter     = 3 * time.Minute
	resultRetention    = 30 * 24 * time.Hour
)

// Runtime 负责把 Probe 结果变成 Monitor 状态，并在达到阈值时写入 Alert。
type Runtime struct {
	db      *store.DB
	queries *sqlc.Queries
	now     func() time.Time
}

func NewRuntime(db *store.DB) *Runtime {
	return &Runtime{
		db:      db,
		queries: sqlc.New(db),
		now:     func() time.Time { return time.Now().UTC() },
	}
}

// Tick 是 worker 每轮要做的拨测后台工作：判定 Heartbeat、标记失联 Probe、清理旧结果。
func (rt *Runtime) Tick(ctx context.Context) error {
	if err := rt.EvaluateHeartbeats(ctx); err != nil {
		return err
	}
	if err := rt.MarkProbeDown(ctx); err != nil {
		return err
	}
	return rt.queries.DeleteOldMonitorResults(ctx, pgtype.Timestamptz{Time: rt.now().Add(-resultRetention), Valid: true})
}

// RecordResult 写入一次检查结果，并更新该 Probe 的连续计数，再汇总 Monitor。
// 立即测试不要走这里，避免污染连续失败计数。
func (rt *Runtime) RecordResult(ctx context.Context, monitorID, probeID pgtype.UUID, result CheckResult, checkedAt time.Time) error {
	detail, err := json.Marshal(result.Detail)
	if err != nil {
		return err
	}
	if _, err := rt.queries.InsertMonitorResult(ctx, sqlc.InsertMonitorResultParams{
		MonitorID: monitorID,
		ProbeID:   probeID,
		Ok:        result.OK,
		LatencyMs: int32(result.LatencyMS),
		Error:     result.Error,
		Detail:    detail,
		CheckedAt: pgtype.Timestamptz{Time: checkedAt.UTC(), Valid: true},
	}); err != nil {
		return err
	}

	mon, err := rt.queries.GetMonitor(ctx, monitorID)
	if err != nil {
		return err
	}
	st := ProbeState{Online: true}
	if row, err := rt.queries.GetMonitorProbeState(ctx, sqlc.GetMonitorProbeStateParams{MonitorID: monitorID, ProbeID: probeID}); err == nil {
		st.ConsecutiveFail = int(row.ConsecutiveFail)
		st.ConsecutiveSuccess = int(row.ConsecutiveSuccess)
		st.Failed = row.Failed
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	st = ApplyCheck(st, result.OK, int(mon.FailThreshold), int(mon.RecoverThreshold))
	if err := rt.queries.UpsertMonitorProbeState(ctx, sqlc.UpsertMonitorProbeStateParams{
		MonitorID:          monitorID,
		ProbeID:            probeID,
		ConsecutiveFail:    int32(st.ConsecutiveFail),
		ConsecutiveSuccess: int32(st.ConsecutiveSuccess),
		Failed:             st.Failed,
		LastOk:             pgtype.Bool{Bool: result.OK, Valid: true},
		LastLatencyMs:      pgtype.Int4{Int32: int32(result.LatencyMS), Valid: true},
		LastError:          result.Error,
		LastCheckedAt:      pgtype.Timestamptz{Time: checkedAt.UTC(), Valid: true},
	}); err != nil {
		return err
	}
	if err := rt.maybeCertAlert(ctx, mon, result); err != nil {
		return err
	}
	return rt.EvaluateMonitor(ctx, mon)
}

// EvaluateMonitor 按在线 Probe 汇总 Monitor，并在 firing/resolved 边沿写 Alert。
func (rt *Runtime) EvaluateMonitor(ctx context.Context, mon sqlc.Monitor) error {
	if !mon.Enabled || mon.DeletedAt.Valid {
		return nil
	}
	probeIDs, err := rt.queries.ListMonitorProbeIDs(ctx, mon.ID)
	if err != nil {
		return err
	}
	states := make([]ProbeState, 0, len(probeIDs))
	onlineCount := 0
	lastLatency := 0
	lastError := ""
	for _, probeID := range probeIDs {
		probe, err := rt.queries.GetProbe(ctx, probeID)
		if err != nil {
			return err
		}
		st := ProbeState{Online: probe.Status == "online"}
		if row, err := rt.queries.GetMonitorProbeState(ctx, sqlc.GetMonitorProbeStateParams{MonitorID: mon.ID, ProbeID: probeID}); err == nil {
			st.Failed = row.Failed
			st.ConsecutiveFail = int(row.ConsecutiveFail)
			st.ConsecutiveSuccess = int(row.ConsecutiveSuccess)
			if row.LastLatencyMs.Valid {
				lastLatency = int(row.LastLatencyMs.Int32)
			}
			lastError = row.LastError
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if st.Online {
			onlineCount++
		}
		states = append(states, st)
	}
	if len(probeIDs) > 0 && onlineCount == 0 {
		return rt.queries.UpdateMonitorRuntime(ctx, sqlc.UpdateMonitorRuntimeParams{
			ID:            mon.ID,
			LastStatus:    "unknown",
			LastLatencyMs: pgtype.Int4{Int32: int32(lastLatency), Valid: lastLatency > 0},
			LastCheckedAt: pgtype.Timestamptz{Time: rt.now(), Valid: true},
		})
	}
	agg := AggregateOnline(states, mon.Severity)
	status := "up"
	if agg.Firing {
		status = agg.Kind
	}
	if err := rt.queries.UpdateMonitorRuntime(ctx, sqlc.UpdateMonitorRuntimeParams{
		ID:            mon.ID,
		LastStatus:    status,
		LastLatencyMs: pgtype.Int4{Int32: int32(lastLatency), Valid: true},
		LastCheckedAt: pgtype.Timestamptz{Time: rt.now(), Valid: true},
	}); err != nil {
		return err
	}
	prev, err := rt.loadMonitorState(ctx, mon.ID)
	if err != nil {
		return err
	}
	if agg.Firing && !prev.Firing {
		title := fmt.Sprintf("%s 拨测失败", mon.Name)
		if lastError != "" {
			title = fmt.Sprintf("%s 拨测失败：%s", mon.Name, lastError)
		}
		if err := rt.emitAlert(ctx, mon.ServiceID, "monitor:"+formatUUID(mon.ID), title, agg.Severity, "firing"); err != nil {
			return err
		}
	}
	if !agg.Firing && prev.Firing {
		if err := rt.emitAlert(ctx, mon.ServiceID, "monitor:"+formatUUID(mon.ID), mon.Name+" 拨测恢复", mon.Severity, "resolved"); err != nil {
			return err
		}
	}
	prev.Firing = agg.Firing
	prev.FiringKind = agg.Kind
	prev.LastEvalAt = pgtype.Timestamptz{Time: rt.now(), Valid: true}
	return rt.saveMonitorState(ctx, prev)
}

// EvaluateHeartbeats 检查所有启用中的 Heartbeat Monitor。
func (rt *Runtime) EvaluateHeartbeats(ctx context.Context) error {
	mons, err := rt.queries.ListEnabledMonitors(ctx)
	if err != nil {
		return err
	}
	now := rt.now()
	for _, mon := range mons {
		if mon.Type != "heartbeat" {
			continue
		}
		st, err := rt.loadMonitorState(ctx, mon.ID)
		if err != nil {
			return err
		}
		last := mon.CreatedAt.Time
		if st.LastHeartbeatAt.Valid {
			last = st.LastHeartbeatAt.Time
		}
		ok := now.Sub(last) <= time.Duration(mon.IntervalSeconds)*time.Second
		probe := ProbeState{ConsecutiveFail: int(st.ConsecutiveFail), ConsecutiveSuccess: int(st.ConsecutiveSuccess), Failed: st.Firing, Online: true}
		// 每个 interval 最多记一次失败，避免 worker 每秒把计数打满。
		if st.LastEvalAt.Valid && now.Sub(st.LastEvalAt.Time) < time.Duration(mon.IntervalSeconds)*time.Second && !ok {
			continue
		}
		probe = ApplyCheck(probe, ok, int(mon.FailThreshold), int(mon.RecoverThreshold))
		status := "up"
		if probe.Failed {
			status = "down"
		} else if !ok {
			status = "pending"
		}
		_ = rt.queries.UpdateMonitorRuntime(ctx, sqlc.UpdateMonitorRuntimeParams{
			ID: mon.ID, LastStatus: status, LastCheckedAt: pgtype.Timestamptz{Time: now, Valid: true},
		})
		if probe.Failed && !st.Firing {
			if err := rt.emitAlert(ctx, mon.ServiceID, "monitor:"+formatUUID(mon.ID), mon.Name+" 心跳超时", mon.Severity, "firing"); err != nil {
				return err
			}
		}
		if !probe.Failed && st.Firing {
			if err := rt.emitAlert(ctx, mon.ServiceID, "monitor:"+formatUUID(mon.ID), mon.Name+" 心跳恢复", mon.Severity, "resolved"); err != nil {
				return err
			}
		}
		st.ConsecutiveFail = int32(probe.ConsecutiveFail)
		st.ConsecutiveSuccess = int32(probe.ConsecutiveSuccess)
		st.Firing = probe.Failed
		st.LastEvalAt = pgtype.Timestamptz{Time: now, Valid: true}
		if err := rt.saveMonitorState(ctx, st); err != nil {
			return err
		}
	}
	return nil
}

// RecordHeartbeat 收下一次打卡，并立刻按成功更新判定。
func (rt *Runtime) RecordHeartbeat(ctx context.Context, mon sqlc.Monitor) error {
	now := rt.now()
	if err := rt.queries.InsertHeartbeat(ctx, sqlc.InsertHeartbeatParams{
		MonitorID:  mon.ID,
		ReceivedAt: pgtype.Timestamptz{Time: now, Valid: true},
	}); err != nil {
		return err
	}
	st, err := rt.loadMonitorState(ctx, mon.ID)
	if err != nil {
		return err
	}
	probe := ProbeState{ConsecutiveFail: int(st.ConsecutiveFail), ConsecutiveSuccess: int(st.ConsecutiveSuccess), Failed: st.Firing, Online: true}
	probe = ApplyCheck(probe, true, int(mon.FailThreshold), int(mon.RecoverThreshold))
	if !probe.Failed && st.Firing {
		if err := rt.emitAlert(ctx, mon.ServiceID, "monitor:"+formatUUID(mon.ID), mon.Name+" 心跳恢复", mon.Severity, "resolved"); err != nil {
			return err
		}
	}
	st.LastHeartbeatAt = pgtype.Timestamptz{Time: now, Valid: true}
	st.ConsecutiveFail = int32(probe.ConsecutiveFail)
	st.ConsecutiveSuccess = int32(probe.ConsecutiveSuccess)
	st.Firing = probe.Failed
	st.LastEvalAt = pgtype.Timestamptz{Time: now, Valid: true}
	if err := rt.saveMonitorState(ctx, st); err != nil {
		return err
	}
	status := "up"
	if probe.Failed {
		status = "down"
	}
	return rt.queries.UpdateMonitorRuntime(ctx, sqlc.UpdateMonitorRuntimeParams{
		ID: mon.ID, LastStatus: status, LastCheckedAt: pgtype.Timestamptz{Time: now, Valid: true},
	})
}

// MarkProbeDown 把超过 3 分钟没心跳的 Probe 标为 offline，并产生失联故障。
func (rt *Runtime) MarkProbeDown(ctx context.Context) error {
	cutoff := rt.now().Add(-probeDownAfter)
	stale, err := rt.queries.MarkStaleProbesOffline(ctx, pgtype.Timestamptz{Time: cutoff, Valid: true})
	if err != nil {
		return err
	}
	svc, err := rt.queries.GetServiceByName(ctx, probeSystemService)
	if err != nil {
		return err
	}
	for _, probe := range stale {
		if err := rt.emitAlert(ctx, svc.ID, "probe:"+formatUUID(probe.ID), probe.Name+" Probe 失联", "P2", "firing"); err != nil {
			return err
		}
	}
	return nil
}

// RecoverProbe 在 Probe 重新心跳后关闭失联故障。
func (rt *Runtime) RecoverProbe(ctx context.Context, probe sqlc.Probe) error {
	svc, err := rt.queries.GetServiceByName(ctx, probeSystemService)
	if err != nil {
		return err
	}
	return rt.emitAlert(ctx, svc.ID, "probe:"+formatUUID(probe.ID), probe.Name+" Probe 恢复", "P2", "resolved")
}

func (rt *Runtime) maybeCertAlert(ctx context.Context, mon sqlc.Monitor, result CheckResult) error {
	if result.Detail == nil {
		return nil
	}
	days, ok := asInt(result.Detail["cert_days_left"])
	if !ok {
		return nil
	}
	st, err := rt.loadMonitorState(ctx, mon.ID)
	if err != nil {
		return err
	}
	threshold := 0
	for _, d := range []int{1, 3, 7, 14} {
		if days <= d {
			threshold = d
			break
		}
	}
	if days < 0 {
		return nil
	}
	if threshold == 0 {
		if st.CertAlertDays.Valid {
			if err := rt.emitAlert(ctx, mon.ServiceID, "monitor:"+formatUUID(mon.ID)+":cert", mon.Name+" 证书恢复", "P3", "resolved"); err != nil {
				return err
			}
			st.CertAlertDays = pgtype.Int4{}
			return rt.saveMonitorState(ctx, st)
		}
		return nil
	}
	if st.CertAlertDays.Valid && int(st.CertAlertDays.Int32) == threshold {
		return nil
	}
	title := fmt.Sprintf("%s 证书将在 %d 天内到期", mon.Name, threshold)
	if err := rt.emitAlert(ctx, mon.ServiceID, "monitor:"+formatUUID(mon.ID)+":cert", title, "P3", "firing"); err != nil {
		return err
	}
	st.CertAlertDays = pgtype.Int4{Int32: int32(threshold), Valid: true}
	return rt.saveMonitorState(ctx, st)
}

func (rt *Runtime) emitAlert(ctx context.Context, serviceID pgtype.UUID, fingerprint, title, severity, status string) error {
	integ, err := rt.queries.GetIntegrationByName(ctx, probeIntegration)
	if err != nil {
		return err
	}
	now := rt.now()
	tx, err := rt.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := rt.queries.WithTx(tx)
	alert, err := q.CreateAlert(ctx, sqlc.CreateAlertParams{
		IntegrationID: integ.ID,
		Fingerprint:   fingerprint,
		ServiceID:     serviceID,
		Title:         title,
		Severity:      severity,
		Status:        status,
		Labels:        []byte(`{"source":"probe"}`),
		Annotations:   []byte(`{}`),
		StartsAt:      pgtype.Timestamptz{Time: now, Valid: true},
		LastSeenAt:    pgtype.Timestamptz{Time: now, Valid: true},
	})
	if err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]string{"alert_id": formatUUID(alert.ID)})
	if _, err := q.CreateJob(ctx, sqlc.CreateJobParams{
		Kind:    "process_alert",
		Payload: payload,
		RunAt:   pgtype.Timestamptz{Time: now, Valid: true},
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (rt *Runtime) loadMonitorState(ctx context.Context, id pgtype.UUID) (sqlc.MonitorState, error) {
	st, err := rt.queries.GetMonitorState(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlc.MonitorState{MonitorID: id}, nil
	}
	return st, err
}

func (rt *Runtime) saveMonitorState(ctx context.Context, st sqlc.MonitorState) error {
	return rt.queries.UpsertMonitorState(ctx, sqlc.UpsertMonitorStateParams{
		MonitorID:          st.MonitorID,
		ConsecutiveFail:    st.ConsecutiveFail,
		ConsecutiveSuccess: st.ConsecutiveSuccess,
		Firing:             st.Firing,
		FiringKind:         st.FiringKind,
		LastHeartbeatAt:    st.LastHeartbeatAt,
		LastEvalAt:         st.LastEvalAt,
		CertAlertDays:      st.CertAlertDays,
		CertExpiresAt:      st.CertExpiresAt,
	})
}

func formatUUID(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	b := id.Bytes
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
