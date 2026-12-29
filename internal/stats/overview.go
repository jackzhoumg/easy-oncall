package stats

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/store"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

// Query is a half-open window [From, To). Alerts are filtered by starts_at
// because the alerts table has no created_at. Incidents use created_at.
// Query 是半开时间窗 [From, To)。告警表没有 created_at，所以用 starts_at 过滤。
type Query struct {
	From      pgtype.Timestamptz
	To        pgtype.Timestamptz
	ServiceID pgtype.UUID
}

// FingerprintCount 是出现次数最多的告警指纹，用来发现反复抖动的告警。
type FingerprintCount struct {
	Fingerprint string `json:"fingerprint"`
	Count       int64  `json:"count"`
}

// UserStat attributes acks to the first ack event actor. If that event is
// missing, assignee_id is used as a fallback.
// UserStat 把认领记到第一次 ack 事件的操作人；若事件缺失，则回退到 assignee_id。
type UserStat struct {
	UserID           string  `json:"user_id"`
	AckCount         int64   `json:"ack_count"`
	AvgHandleSeconds float64 `json:"avg_handle_seconds"`
}

// Result 是值班运营看板常用指标：
// MTTA = 平均认领时间，MTTR = 平均恢复时间，NoiseReduction = 告警被收敛成故障后的降噪比例。
type Result struct {
	AlertCount      int64              `json:"alert_count"`
	IncidentCount   int64              `json:"incident_count"`
	NoiseReduction  float64            `json:"noise_reduction"`
	MTTASeconds     float64            `json:"mtta_seconds"`
	MTTRSeconds     float64            `json:"mttr_seconds"`
	AckRate         float64            `json:"ack_rate"`
	EscalateRate    float64            `json:"escalate_rate"`
	AutoResolveRate float64            `json:"auto_resolve_rate"`
	TopFingerprints []FingerprintCount `json:"top_fingerprints"`
	UserStats       []UserStat         `json:"user_stats"`
}

// NoiseReduction 计算 1 - 故障数/告警数。告警很多但故障很少，说明去重和聚合有效。
func NoiseReduction(alertCount, incidentCount int64) float64 {
	if alertCount == 0 {
		return 0
	}
	return 1 - float64(incidentCount)/float64(alertCount)
}

// Overview 汇总时间窗内的告警与故障统计。分母为 0 时比率保持 0，避免除零。
func Overview(ctx context.Context, db *store.DB, q Query) (Result, error) {
	queries := sqlc.New(db)
	alertCount, err := queries.CountStatsAlerts(ctx, sqlc.CountStatsAlertsParams{
		FromTime:  q.From,
		ToTime:    q.To,
		ServiceID: q.ServiceID,
	})
	if err != nil {
		return Result{}, err
	}
	incidentCount, err := queries.CountStatsIncidents(ctx, sqlc.CountStatsIncidentsParams{
		FromTime:  q.From,
		ToTime:    q.To,
		ServiceID: q.ServiceID,
	})
	if err != nil {
		return Result{}, err
	}
	mtta, err := queries.AvgStatsMTTASeconds(ctx, sqlc.AvgStatsMTTASecondsParams{
		FromTime:  q.From,
		ToTime:    q.To,
		ServiceID: q.ServiceID,
	})
	if err != nil {
		return Result{}, err
	}
	mttr, err := queries.AvgStatsMTTRSeconds(ctx, sqlc.AvgStatsMTTRSecondsParams{
		FromTime:  q.From,
		ToTime:    q.To,
		ServiceID: q.ServiceID,
	})
	if err != nil {
		return Result{}, err
	}
	acked, err := queries.CountStatsAckedIncidents(ctx, sqlc.CountStatsAckedIncidentsParams{
		FromTime:  q.From,
		ToTime:    q.To,
		ServiceID: q.ServiceID,
	})
	if err != nil {
		return Result{}, err
	}
	escalated, err := queries.CountStatsEscalatedIncidents(ctx, sqlc.CountStatsEscalatedIncidentsParams{
		FromTime:  q.From,
		ToTime:    q.To,
		ServiceID: q.ServiceID,
	})
	if err != nil {
		return Result{}, err
	}
	resolved, err := queries.CountStatsResolvedIncidents(ctx, sqlc.CountStatsResolvedIncidentsParams{
		FromTime:  q.From,
		ToTime:    q.To,
		ServiceID: q.ServiceID,
	})
	if err != nil {
		return Result{}, err
	}
	autoResolved, err := queries.CountStatsAutoResolvedIncidents(ctx, sqlc.CountStatsAutoResolvedIncidentsParams{
		FromTime:  q.From,
		ToTime:    q.To,
		ServiceID: q.ServiceID,
	})
	if err != nil {
		return Result{}, err
	}
	topRows, err := queries.ListStatsTopFingerprints(ctx, sqlc.ListStatsTopFingerprintsParams{
		FromTime:  q.From,
		ToTime:    q.To,
		ServiceID: q.ServiceID,
	})
	if err != nil {
		return Result{}, err
	}
	userRows, err := queries.ListStatsUserAcks(ctx, sqlc.ListStatsUserAcksParams{
		FromTime:  q.From,
		ToTime:    q.To,
		ServiceID: q.ServiceID,
	})
	if err != nil {
		return Result{}, err
	}

	out := Result{
		AlertCount:      alertCount,
		IncidentCount:   incidentCount,
		NoiseReduction:  NoiseReduction(alertCount, incidentCount),
		MTTASeconds:     mtta,
		MTTRSeconds:     mttr,
		TopFingerprints: make([]FingerprintCount, 0, len(topRows)),
		UserStats:       make([]UserStat, 0, len(userRows)),
	}
	// 分母为 0 时比率保持 0，避免除零。
	if incidentCount > 0 {
		out.AckRate = float64(acked) / float64(incidentCount)
		out.EscalateRate = float64(escalated) / float64(incidentCount)
	}
	if resolved > 0 {
		out.AutoResolveRate = float64(autoResolved) / float64(resolved)
	}
	for _, row := range topRows {
		out.TopFingerprints = append(out.TopFingerprints, FingerprintCount{
			Fingerprint: row.Fingerprint,
			Count:       row.Count,
		})
	}
	for _, row := range userRows {
		out.UserStats = append(out.UserStats, UserStat{
			UserID:           formatUUID(row.UserID),
			AckCount:         row.AckCount,
			AvgHandleSeconds: row.AvgHandleSeconds,
		})
	}
	return out, nil
}

// formatUUID 把 UUID 格式化成带连字符的小写字符串；无效值返回空串。
func formatUUID(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	b := id.Bytes
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
