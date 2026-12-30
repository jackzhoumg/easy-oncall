package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/auth"
	"github.com/jackzhoumg/easy-oncall/internal/ingest"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

// handleWebhookIngest 接收自定义 webhook 告警。
func (s *Server) handleWebhookIngest(w http.ResponseWriter, r *http.Request) {
	s.handleIngest(w, r, "webhook")
}

// handleAlertmanagerIngest 接收 Prometheus Alertmanager webhook。
func (s *Server) handleAlertmanagerIngest(w http.ResponseWriter, r *http.Request) {
	s.handleIngest(w, r, "alertmanager")
}

// handleIngest 是告警接入入口。先用集成密钥鉴权，再按 webhook / alertmanager 归一化，最后逐条入库并入队 process_alert。
func (s *Server) handleIngest(w http.ResponseWriter, r *http.Request, wantType string) {
	// 鉴权：集成密钥。类型不匹配或已禁用也当未授权，避免 webhook 密钥打到 alertmanager 入口。
	integration, ok := s.authenticateIntegration(w, r)
	if !ok {
		return
	}
	if !integration.Enabled || integration.Type != wantType {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var payload any
	if err := decodeJSON(r, &payload); err != nil {
		if errors.Is(err, errBodyTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}

	events, err := normalizeIngestEvents(integration, payload, wantType)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_event")
		return
	}

	accepted := 0
	for _, ev := range events {
		dropped, persistErr := s.persistAlert(r, integration, ev, wantType)
		if persistErr != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		if !dropped {
			accepted++
		}
	}
	if err := s.noteIntegrationEvent(r.Context(), integration); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "accepted", "accepted": accepted})
}

func (s *Server) noteIntegrationEvent(ctx context.Context, integration sqlc.Integration) error {
	now := time.Now().UTC()
	if _, err := s.queries.TouchIntegrationEvent(ctx, sqlc.TouchIntegrationEventParams{
		ID:          integration.ID,
		LastEventAt: pgtype.Timestamptz{Time: now, Valid: true},
	}); err != nil {
		return err
	}
	return s.resolveNoEventIncident(ctx, integration, now)
}

func (s *Server) resolveNoEventIncident(ctx context.Context, integration sqlc.Integration, now time.Time) error {
	fingerprint := "no-event:" + formatUUID(integration.ID)
	inc, err := s.queries.GetIncidentByFingerprint(ctx, fingerprint)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if inc.Status == "Resolved" {
		return nil
	}
	ts := pgtype.Timestamptz{Time: now, Valid: true}
	if _, err := s.queries.AutoResolveIncident(ctx, sqlc.AutoResolveIncidentParams{
		ID:         inc.ID,
		ResolvedAt: ts,
	}); err != nil {
		return err
	}
	if _, err := s.queries.CreateIncidentEvent(ctx, sqlc.CreateIncidentEventParams{
		IncidentID: inc.ID,
		Source:     "system",
		Action:     "auto_resolved",
		Detail:     []byte(`{"reason":"integration_event_resumed"}`),
	}); err != nil {
		return err
	}
	_, err = s.queries.MarkFiringAlertsResolved(ctx, sqlc.MarkFiringAlertsResolvedParams{
		ServiceID:   inc.ServiceID,
		Fingerprint: fingerprint,
		LastSeenAt:  ts,
	})
	return err
}

func normalizeIngestEvents(integration sqlc.Integration, payload any, wantType string) ([]ingest.Event, error) {
	if wantType == "alertmanager" {
		return ingest.NormalizeAlertmanager(payload)
	}
	switch integration.Source {
	case "nightingale":
		ev, err := ingest.NormalizeNightingale(payload)
		if err != nil {
			return nil, err
		}
		return []ingest.Event{ev}, nil
	case "zabbix":
		ev, err := ingest.NormalizeZabbix(payload)
		if err != nil {
			return nil, err
		}
		return []ingest.Event{ev}, nil
	default:
		mapped, err := ingest.ApplyFieldMapping(payload, integration.FieldMapping)
		if err != nil {
			return nil, err
		}
		ev, err := ingest.NormalizeWebhook(mapped)
		if err != nil {
			return nil, err
		}
		return []ingest.Event{ev}, nil
	}
}

// authenticateIntegration 用集成密钥的 SHA-256 哈希查库。明文密钥只在创建集成时返回一次。
func (s *Server) authenticateIntegration(w http.ResponseWriter, r *http.Request) (sqlc.Integration, bool) {
	key := integrationKey(r)
	if key == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return sqlc.Integration{}, false
	}
	row, err := s.queries.GetIntegrationByKeyHash(r.Context(), auth.HashToken(key))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return sqlc.Integration{}, false
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return sqlc.Integration{}, false
	}
	return row, true
}

// integrationKey 从 Authorization: Bearer 或路径参数取出集成密钥。
// Bearer 优先，这样 Alertmanager 可以用 credentials_file，URL 里不再出现密钥。
func integrationKey(r *http.Request) string {
	authz := strings.TrimSpace(r.Header.Get("Authorization"))
	const prefix = "Bearer "
	if len(authz) >= len(prefix) && strings.EqualFold(authz[:len(prefix)], prefix) {
		if token := strings.TrimSpace(authz[len(prefix):]); token != "" {
			return token
		}
	}
	return strings.TrimSpace(r.PathValue("key"))
}

// persistAlert 把归一化事件写入 alerts，并在同一事务里创建 process_alert 任务。
// 带 event_id 时先查重；唯一约束冲突也视为成功。这是接入层幂等，防止监控系统重试造成重复告警。
func (s *Server) persistAlert(r *http.Request, integration sqlc.Integration, ev ingest.Event, source string) (bool, error) {
	ev.Labels = ingest.EnrichLabels(ev.Labels, integration.ExtraLabels)
	dropMatchers, err := ingest.ParseMatchers(integration.DropMatchers)
	if err != nil {
		return false, err
	}
	if len(dropMatchers) > 0 && ingest.MatchLabels(ev.Labels, dropMatchers) {
		return true, nil
	}

	// 幂等：同一集成下相同 event_id 的重试直接当成功，不再插入。
	if ev.EventID != "" {
		_, err := s.queries.GetAlertByIntegrationEventID(r.Context(), sqlc.GetAlertByIntegrationEventIDParams{
			IntegrationID: integration.ID,
			EventID:       pgtype.Text{String: ev.EventID, Valid: true},
		})
		if err == nil {
			return false, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return false, err
		}
	}

	// 路由到服务：决定这条告警走哪条升级策略、用哪套 ignore_labels 算指纹。
	svc, err := s.routeService(r, integration, ev)
	if err != nil {
		return false, err
	}

	fingerprint := ev.Fingerprint
	// 上游没给指纹时，用服务名 + 标题 + labels 计算。ignore_labels 去掉 instance 这类高基数标签。
	if fingerprint == "" {
		title := ev.Title
		if source == "alertmanager" && ev.AlertName != "" {
			title = ev.AlertName
		}
		fingerprint = ingest.Fingerprint(svc.Name, title, ev.Labels, svc.IgnoreLabels)
	}

	labels, err := json.Marshal(ev.Labels)
	if err != nil {
		return false, err
	}
	annotations, err := json.Marshal(ev.Annotations)
	if err != nil {
		return false, err
	}
	now := time.Now().UTC()
	startsAt := ev.StartsAt
	if startsAt.IsZero() {
		startsAt = now
	}

	// 告警行和 process_alert 任务必须同一事务提交，避免入库成功但 worker 永远看不到任务。
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		return false, err
	}
	defer tx.Rollback(r.Context())
	q := s.queries.WithTx(tx)

	alert, err := q.CreateAlert(r.Context(), sqlc.CreateAlertParams{
		IntegrationID: integration.ID,
		EventID:       optionalText(ev.EventID),
		Fingerprint:   fingerprint,
		ServiceID:     svc.ID,
		Title:         ev.Title,
		Severity:      ev.Severity,
		Status:        ev.Status,
		Labels:        labels,
		Annotations:   annotations,
		StartsAt:      pgtype.Timestamptz{Time: startsAt, Valid: true},
		LastSeenAt:    pgtype.Timestamptz{Time: now, Valid: true},
	})
	if err != nil {
		if isUniqueViolation(err) && ev.EventID != "" {
			return false, nil
		}
		return false, err
	}

	payload, err := json.Marshal(map[string]string{"alert_id": formatUUID(alert.ID)})
	if err != nil {
		return false, err
	}
	// 入队后由 worker 做静默、去重、聚合、建故障。接入层只负责收下并排队。
	if _, err := q.CreateJob(r.Context(), sqlc.CreateJobParams{
		Kind:      "process_alert",
		Payload:   payload,
		RunAt:     pgtype.Timestamptz{Time: now, Valid: true},
		UniqueKey: pgtype.Text{},
	}); err != nil {
		return false, err
	}
	return false, tx.Commit(r.Context())
}

// routeService 决定告警归属哪个服务：事件里的 service 名 → 接入路由规则 → 集成默认服务 → unrouted 兜底。
func (s *Server) routeService(r *http.Request, integration sqlc.Integration, ev ingest.Event) (sqlc.Service, error) {
	name := strings.TrimSpace(ev.Service)
	if name == "" {
		name = strings.TrimSpace(ev.Labels["service"])
	}
	if name != "" {
		svc, err := s.queries.GetServiceByName(r.Context(), name)
		if err == nil {
			return svc, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Service{}, err
		}
		return s.queries.GetServiceByName(r.Context(), unroutedServiceName)
	}
	routes, err := s.queries.ListIntegrationRoutes(r.Context(), integration.ID)
	if err != nil {
		return sqlc.Service{}, err
	}
	for _, route := range routes {
		matchers, parseErr := ingest.ParseMatchers(route.Matchers)
		if parseErr != nil {
			continue
		}
		if ingest.MatchLabels(ev.Labels, matchers) {
			svc, getErr := s.queries.GetService(r.Context(), route.ServiceID)
			if getErr == nil {
				return svc, nil
			}
			if !errors.Is(getErr, pgx.ErrNoRows) {
				return sqlc.Service{}, getErr
			}
		}
	}
	if integration.DefaultServiceID.Valid {
		svc, err := s.queries.GetService(r.Context(), integration.DefaultServiceID)
		if err == nil {
			return svc, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Service{}, err
		}
	}
	return s.queries.GetServiceByName(r.Context(), unroutedServiceName)
}
