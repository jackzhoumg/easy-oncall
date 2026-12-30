package stats

import (
	"context"
	"fmt"
	"sort"
	"time"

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

// GovernanceItem 是高频噪音治理表的一行：可读标题、服务、占比、自愈特征和最近样本。
type GovernanceItem struct {
	Fingerprint       string  `json:"fingerprint"`
	Title             string  `json:"title"`
	ServiceID         string  `json:"service_id"`
	ServiceName       string  `json:"service_name"`
	Count             int64   `json:"count"`
	Share             float64 `json:"share"`
	AutoResolveRate   float64 `json:"auto_resolve_rate"`
	AvgResolveSeconds float64 `json:"avg_resolve_seconds"`
	Flapping          bool    `json:"flapping"`
	SampleIncidentID  string  `json:"sample_incident_id,omitempty"`
}

// HourlyCount 是 Asia/Shanghai 某一小时的告警或故障次数。
type HourlyCount struct {
	Hour  int   `json:"hour"`
	Count int64 `json:"count"`
}

// UserStat attributes acks to the first ack event actor. If that event is
// missing, assignee_id is used as a fallback.
// UserStat 把认领记到第一次 ack 事件的操作人；若事件缺失，则回退到 assignee_id。
type UserStat struct {
	UserID           string  `json:"user_id"`
	DisplayName      string  `json:"display_name"`
	AckCount         int64   `json:"ack_count"`
	ResolveCount     int64   `json:"resolve_count"`
	AvgHandleSeconds float64 `json:"avg_handle_seconds"`
	OffHoursAckCount int64   `json:"off_hours_ack_count"`
}

// TrendPoint 是一个时间桶里的告警量和真实人工故障量。
type TrendPoint struct {
	Bucket             string `json:"bucket"`
	AlertCount         int64  `json:"alert_count"`
	HumanIncidentCount int64  `json:"human_incident_count"`
}

// AlertDelta 比较同一告警在本期和上期的次数，用来看哪类变多或变少。
type AlertDelta struct {
	Fingerprint   string `json:"fingerprint"`
	Title         string `json:"title"`
	ServiceID     string `json:"service_id"`
	ServiceName   string `json:"service_name"`
	CurrentCount  int64  `json:"current_count"`
	PreviousCount int64  `json:"previous_count"`
	Delta         int64  `json:"delta"`
}

// Result 是值班运营看板常用指标：
// MTTA = 平均认领时间，MTTR = 平均恢复时间，NoiseReduction = 告警被收敛成故障后的降噪比例。
type Result struct {
	AlertCount       int64              `json:"alert_count"`
	IncidentCount    int64              `json:"incident_count"`
	NoiseReduction   float64            `json:"noise_reduction"`
	MTTASeconds      float64            `json:"mtta_seconds"`
	MTTRSeconds      float64            `json:"mttr_seconds"`
	AckRate          float64            `json:"ack_rate"`
	EscalateRate     float64            `json:"escalate_rate"`
	AutoResolveRate  float64            `json:"auto_resolve_rate"`
	TopFingerprints  []FingerprintCount `json:"top_fingerprints"`
	UserStats        []UserStat         `json:"user_stats"`
	NoiseRatio       float64            `json:"noise_ratio"`
	NoiseRatioDelta  float64            `json:"noise_ratio_delta"`
	OffHoursPages    int64              `json:"off_hours_pages"`
	HumanMTTASeconds float64            `json:"human_mtta_seconds"`
	HumanMTTRSeconds float64            `json:"human_mttr_seconds"`
	TopAlerts        []GovernanceItem   `json:"top_alerts"`
	Hourly           []HourlyCount      `json:"hourly"`
	TrendGrain       string             `json:"trend_grain"`
	Trend            []TrendPoint       `json:"trend"`
	PrevTrend        []TrendPoint       `json:"prev_trend"`
	AlertDeltas      []AlertDelta       `json:"alert_deltas"`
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
	noiseCount, err := queries.CountStatsNoiseIncidents(ctx, sqlc.CountStatsNoiseIncidentsParams{
		FromTime:  q.From,
		ToTime:    q.To,
		ServiceID: q.ServiceID,
	})
	if err != nil {
		return Result{}, err
	}
	offHours, err := queries.CountStatsOffHoursIncidents(ctx, sqlc.CountStatsOffHoursIncidentsParams{
		FromTime:  q.From,
		ToTime:    q.To,
		ServiceID: q.ServiceID,
	})
	if err != nil {
		return Result{}, err
	}
	humanMTTA, err := queries.AvgStatsHumanMTTASeconds(ctx, sqlc.AvgStatsHumanMTTASecondsParams{
		FromTime:  q.From,
		ToTime:    q.To,
		ServiceID: q.ServiceID,
	})
	if err != nil {
		return Result{}, err
	}
	humanMTTR, err := queries.AvgStatsHumanMTTRSeconds(ctx, sqlc.AvgStatsHumanMTTRSecondsParams{
		FromTime:  q.From,
		ToTime:    q.To,
		ServiceID: q.ServiceID,
	})
	if err != nil {
		return Result{}, err
	}
	govRows, err := queries.ListStatsTopGovernance(ctx, sqlc.ListStatsTopGovernanceParams{
		FromTime:  q.From,
		ToTime:    q.To,
		ServiceID: q.ServiceID,
	})
	if err != nil {
		return Result{}, err
	}
	hourlyAlertRows, err := queries.ListStatsHourlyAlerts(ctx, sqlc.ListStatsHourlyAlertsParams{
		FromTime:  q.From,
		ToTime:    q.To,
		ServiceID: q.ServiceID,
	})
	if err != nil {
		return Result{}, err
	}
	hourlyIncidentRows, err := queries.ListStatsHourlyIncidents(ctx, sqlc.ListStatsHourlyIncidentsParams{
		FromTime:  q.From,
		ToTime:    q.To,
		ServiceID: q.ServiceID,
	})
	if err != nil {
		return Result{}, err
	}
	resolveRows, err := queries.ListStatsUserResolves(ctx, sqlc.ListStatsUserResolvesParams{
		FromTime:  q.From,
		ToTime:    q.To,
		ServiceID: q.ServiceID,
	})
	if err != nil {
		return Result{}, err
	}

	out := Result{
		AlertCount:       alertCount,
		IncidentCount:    incidentCount,
		NoiseReduction:   NoiseReduction(alertCount, incidentCount),
		MTTASeconds:      mtta,
		MTTRSeconds:      mttr,
		HumanMTTASeconds: humanMTTA,
		HumanMTTRSeconds: humanMTTR,
		OffHoursPages:    offHours,
		TopFingerprints:  make([]FingerprintCount, 0, len(topRows)),
		UserStats:        make([]UserStat, 0, len(userRows)),
		TopAlerts:        make([]GovernanceItem, 0, len(govRows)),
		Hourly:           emptyHourly(),
		Trend:            []TrendPoint{},
		PrevTrend:        []TrendPoint{},
		AlertDeltas:      []AlertDelta{},
	}
	// 分母为 0 时比率保持 0，避免除零。
	if incidentCount > 0 {
		out.AckRate = float64(acked) / float64(incidentCount)
		out.EscalateRate = float64(escalated) / float64(incidentCount)
	}
	if resolved > 0 {
		out.AutoResolveRate = float64(autoResolved) / float64(resolved)
	}
	if incidentCount > 0 {
		out.NoiseRatio = float64(noiseCount) / float64(incidentCount)
	}
	prevRatio, err := previousNoiseRatio(ctx, queries, q)
	if err != nil {
		return Result{}, err
	}
	out.NoiseRatioDelta = out.NoiseRatio - prevRatio
	for _, row := range topRows {
		out.TopFingerprints = append(out.TopFingerprints, FingerprintCount{
			Fingerprint: row.Fingerprint,
			Count:       row.Count,
		})
	}
	userIndex := map[string]int{}
	for _, row := range userRows {
		userIndex[formatUUID(row.UserID)] = len(out.UserStats)
		out.UserStats = append(out.UserStats, UserStat{
			UserID:           formatUUID(row.UserID),
			DisplayName:      row.DisplayName,
			AckCount:         row.AckCount,
			AvgHandleSeconds: row.AvgHandleSeconds,
			OffHoursAckCount: row.OffHoursAckCount,
		})
	}
	for _, row := range resolveRows {
		id := formatUUID(row.UserID)
		if idx, ok := userIndex[id]; ok {
			out.UserStats[idx].ResolveCount = row.ResolveCount
			continue
		}
		userIndex[id] = len(out.UserStats)
		out.UserStats = append(out.UserStats, UserStat{
			UserID:       id,
			DisplayName:  row.DisplayName,
			ResolveCount: row.ResolveCount,
		})
	}
	shareBase := alertCount
	if shareBase == 0 {
		shareBase = incidentCount
	}
	for _, row := range govRows {
		item := GovernanceItem{
			Fingerprint:       row.Fingerprint,
			Title:             row.Title,
			ServiceID:         formatUUID(row.ServiceID),
			ServiceName:       row.ServiceName,
			Count:             row.Count,
			AvgResolveSeconds: row.AvgResolveSeconds,
			SampleIncidentID:  formatUUID(row.SampleIncidentID),
		}
		if shareBase > 0 {
			item.Share = float64(row.Count) / float64(shareBase)
		}
		if row.Resolved > 0 {
			item.AutoResolveRate = float64(row.AutoResolved) / float64(row.Resolved)
		}
		item.Flapping = item.AutoResolveRate >= 0.9 && row.AvgResolveSeconds > 0 && row.AvgResolveSeconds <= 60
		out.TopAlerts = append(out.TopAlerts, item)
	}
	hourlySource := hourlyAlertRows
	if alertCount == 0 {
		hourlySource = make([]sqlc.ListStatsHourlyAlertsRow, 0, len(hourlyIncidentRows))
		for _, row := range hourlyIncidentRows {
			hourlySource = append(hourlySource, sqlc.ListStatsHourlyAlertsRow{Hour: row.Hour, Count: row.Count})
		}
	}
	for _, row := range hourlySource {
		if row.Hour >= 0 && row.Hour < 24 {
			out.Hourly[row.Hour].Count = row.Count
		}
	}
	if err := fillGovernanceTrend(ctx, queries, q, &out); err != nil {
		return Result{}, err
	}
	return out, nil
}

func fillGovernanceTrend(ctx context.Context, queries *sqlc.Queries, q Query, out *Result) error {
	if !q.From.Valid || !q.To.Valid {
		return nil
	}
	grain := "day"
	if q.To.Time.Sub(q.From.Time) <= 48*time.Hour {
		grain = "hour"
	}
	out.TrendGrain = grain
	trend, err := loadTrend(ctx, queries, q, grain)
	if err != nil {
		return err
	}
	out.Trend = trend
	window := q.To.Time.Sub(q.From.Time)
	prev := Query{
		From:      pgtype.Timestamptz{Time: q.From.Time.Add(-window), Valid: true},
		To:        q.From,
		ServiceID: q.ServiceID,
	}
	prevTrend, err := loadTrend(ctx, queries, prev, grain)
	if err != nil {
		return err
	}
	out.PrevTrend = prevTrend
	deltas, err := loadAlertDeltas(ctx, queries, q, prev)
	if err != nil {
		return err
	}
	out.AlertDeltas = deltas
	return nil
}

func loadTrend(ctx context.Context, queries *sqlc.Queries, q Query, grain string) ([]TrendPoint, error) {
	buckets := trendBuckets(q.From.Time, q.To.Time, grain)
	points := make([]TrendPoint, len(buckets))
	index := map[string]int{}
	for i, bucket := range buckets {
		points[i] = TrendPoint{Bucket: bucket}
		index[bucket] = i
	}
	alertCounts, humanCounts, err := trendCounts(ctx, queries, q, grain)
	if err != nil {
		return nil, err
	}
	for bucket, count := range alertCounts {
		if i, ok := index[bucket]; ok {
			points[i].AlertCount = count
		}
	}
	for bucket, count := range humanCounts {
		if i, ok := index[bucket]; ok {
			points[i].HumanIncidentCount = count
		}
	}
	return points, nil
}

func trendCounts(ctx context.Context, queries *sqlc.Queries, q Query, grain string) (map[string]int64, map[string]int64, error) {
	alerts := map[string]int64{}
	humans := map[string]int64{}
	if grain == "hour" {
		alertRows, err := queries.ListStatsHourlyAlertTrend(ctx, sqlc.ListStatsHourlyAlertTrendParams{
			FromTime: q.From, ToTime: q.To, ServiceID: q.ServiceID,
		})
		if err != nil {
			return nil, nil, err
		}
		humanRows, err := queries.ListStatsHourlyHumanIncidentTrend(ctx, sqlc.ListStatsHourlyHumanIncidentTrendParams{
			FromTime: q.From, ToTime: q.To, ServiceID: q.ServiceID,
		})
		if err != nil {
			return nil, nil, err
		}
		for _, row := range alertRows {
			alerts[row.Bucket] = row.Count
		}
		for _, row := range humanRows {
			humans[row.Bucket] = row.Count
		}
		return alerts, humans, nil
	}
	alertRows, err := queries.ListStatsDailyAlertTrend(ctx, sqlc.ListStatsDailyAlertTrendParams{
		FromTime: q.From, ToTime: q.To, ServiceID: q.ServiceID,
	})
	if err != nil {
		return nil, nil, err
	}
	humanRows, err := queries.ListStatsDailyHumanIncidentTrend(ctx, sqlc.ListStatsDailyHumanIncidentTrendParams{
		FromTime: q.From, ToTime: q.To, ServiceID: q.ServiceID,
	})
	if err != nil {
		return nil, nil, err
	}
	for _, row := range alertRows {
		alerts[row.Bucket] = row.Count
	}
	for _, row := range humanRows {
		humans[row.Bucket] = row.Count
	}
	return alerts, humans, nil
}

func trendBuckets(from, to time.Time, grain string) []string {
	loc := time.FixedZone("Asia/Shanghai", 8*3600)
	start := from.In(loc)
	end := to.In(loc)
	out := []string{}
	if grain == "hour" {
		cursor := time.Date(start.Year(), start.Month(), start.Day(), start.Hour(), 0, 0, 0, loc)
		for cursor.Before(end) {
			out = append(out, cursor.Format("2006-01-02T15:00"))
			cursor = cursor.Add(time.Hour)
		}
		return out
	}
	cursor := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, loc)
	last := end.Add(-time.Nanosecond)
	lastDay := time.Date(last.Year(), last.Month(), last.Day(), 0, 0, 0, 0, loc)
	for !cursor.After(lastDay) {
		out = append(out, cursor.Format("2006-01-02"))
		cursor = cursor.Add(24 * time.Hour)
	}
	return out
}

func loadAlertDeltas(ctx context.Context, queries *sqlc.Queries, current, previous Query) ([]AlertDelta, error) {
	currentRows, err := queries.ListStatsAlertTitleCounts(ctx, sqlc.ListStatsAlertTitleCountsParams{
		FromTime: current.From, ToTime: current.To, ServiceID: current.ServiceID,
	})
	if err != nil {
		return nil, err
	}
	previousRows, err := queries.ListStatsAlertTitleCounts(ctx, sqlc.ListStatsAlertTitleCountsParams{
		FromTime: previous.From, ToTime: previous.To, ServiceID: previous.ServiceID,
	})
	if err != nil {
		return nil, err
	}
	type key struct{ fingerprint, serviceID string }
	merged := map[key]AlertDelta{}
	for _, row := range currentRows {
		k := key{row.Fingerprint, formatUUID(row.ServiceID)}
		merged[k] = AlertDelta{
			Fingerprint:  row.Fingerprint,
			Title:        row.Title,
			ServiceID:    formatUUID(row.ServiceID),
			ServiceName:  row.ServiceName,
			CurrentCount: row.Count,
		}
	}
	for _, row := range previousRows {
		k := key{row.Fingerprint, formatUUID(row.ServiceID)}
		item := merged[k]
		if item.Fingerprint == "" {
			item = AlertDelta{
				Fingerprint: row.Fingerprint,
				Title:       row.Title,
				ServiceID:   formatUUID(row.ServiceID),
				ServiceName: row.ServiceName,
			}
		}
		item.PreviousCount = row.Count
		merged[k] = item
	}
	out := make([]AlertDelta, 0, len(merged))
	for _, item := range merged {
		item.Delta = item.CurrentCount - item.PreviousCount
		if item.Delta == 0 {
			continue
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		left, right := abs64(out[i].Delta), abs64(out[j].Delta)
		if left != right {
			return left > right
		}
		if out[i].CurrentCount != out[j].CurrentCount {
			return out[i].CurrentCount > out[j].CurrentCount
		}
		return out[i].Fingerprint < out[j].Fingerprint
	})
	if len(out) > 8 {
		out = out[:8]
	}
	return out, nil
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func emptyHourly() []HourlyCount {
	out := make([]HourlyCount, 24)
	for hour := 0; hour < 24; hour++ {
		out[hour] = HourlyCount{Hour: hour}
	}
	return out
}

func previousNoiseRatio(ctx context.Context, queries *sqlc.Queries, q Query) (float64, error) {
	if !q.From.Valid || !q.To.Valid {
		return 0, nil
	}
	window := q.To.Time.Sub(q.From.Time)
	if window <= 0 {
		return 0, nil
	}
	prev := Query{
		From:      pgtype.Timestamptz{Time: q.From.Time.Add(-window), Valid: true},
		To:        q.From,
		ServiceID: q.ServiceID,
	}
	incidents, err := queries.CountStatsIncidents(ctx, sqlc.CountStatsIncidentsParams{
		FromTime:  prev.From,
		ToTime:    prev.To,
		ServiceID: prev.ServiceID,
	})
	if err != nil {
		return 0, err
	}
	if incidents == 0 {
		return 0, nil
	}
	noise, err := queries.CountStatsNoiseIncidents(ctx, sqlc.CountStatsNoiseIncidentsParams{
		FromTime:  prev.From,
		ToTime:    prev.To,
		ServiceID: prev.ServiceID,
	})
	if err != nil {
		return 0, err
	}
	return float64(noise) / float64(incidents), nil
}

// formatUUID 把 UUID 格式化成带连字符的小写字符串；无效值返回空串。
func formatUUID(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	b := id.Bytes
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
