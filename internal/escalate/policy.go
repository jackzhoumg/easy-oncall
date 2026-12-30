package escalate

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/ingest"
	"github.com/jackzhoumg/easy-oncall/internal/schedule"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

// ResolveIncidentPolicy 按服务默认策略和服务升级规则选出故障当前应使用的策略。
func ResolveIncidentPolicy(ctx context.Context, q *sqlc.Queries, inc sqlc.Incident, now time.Time) (sqlc.EscalationPolicy, error) {
	svc, err := q.GetService(ctx, inc.ServiceID)
	if err != nil {
		return sqlc.EscalationPolicy{}, err
	}
	policyID := svc.EscalationPolicyID
	if matched, matchErr := matchServicePolicy(ctx, q, svc.ID, inc, now); matchErr == nil && matched.Valid {
		policyID = matched
	}
	return q.GetEscalationPolicy(ctx, policyID)
}

func matchServicePolicy(ctx context.Context, q *sqlc.Queries, serviceID pgtype.UUID, inc sqlc.Incident, now time.Time) (pgtype.UUID, error) {
	rules, err := q.ListServiceEscalationRules(ctx, serviceID)
	if err != nil {
		return pgtype.UUID{}, err
	}
	labels := incidentAlertLabels(ctx, q, inc.ID)
	local := now.In(schedule.Location())
	for _, rule := range rules {
		if len(rule.MatchSeverities) > 0 && !containsString(rule.MatchSeverities, inc.Severity) {
			continue
		}
		if !hoursCover(rule.HoursStart.String, rule.HoursEnd.String, local) && (rule.HoursStart.Valid || rule.HoursEnd.Valid) {
			continue
		}
		matchers, parseErr := ingest.ParseMatchers(rule.MatchLabels)
		if parseErr != nil {
			continue
		}
		if len(matchers) > 0 && !ingest.MatchLabels(labels, matchers) {
			continue
		}
		return rule.PolicyID, nil
	}
	return pgtype.UUID{}, nil
}

func incidentAlertLabels(ctx context.Context, q *sqlc.Queries, incidentID pgtype.UUID) map[string]string {
	alerts, err := q.ListAlertsByIncident(ctx, incidentID)
	if err != nil || len(alerts) == 0 {
		return map[string]string{}
	}
	latest := alerts[0]
	for _, alert := range alerts[1:] {
		if alert.LastSeenAt.Time.After(latest.LastSeenAt.Time) {
			latest = alert
		}
	}
	return decodeAlertLabels(latest.Labels)
}

func decodeAlertLabels(raw []byte) map[string]string {
	out := map[string]string{}
	if len(raw) == 0 {
		return out
	}
	var labels map[string]string
	if err := json.Unmarshal(raw, &labels); err == nil {
		return labels
	}
	var generic map[string]any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return out
	}
	for key, value := range generic {
		out[key] = fmt.Sprint(value)
	}
	return out
}
