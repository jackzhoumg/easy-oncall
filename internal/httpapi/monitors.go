package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/auth"
	"github.com/jackzhoumg/easy-oncall/internal/monitor"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

type monitorResponse struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	Type             string          `json:"type"`
	Enabled          bool            `json:"enabled"`
	Spec             json.RawMessage `json:"spec"`
	ServiceID        string          `json:"service_id"`
	Severity         string          `json:"severity"`
	IntervalSeconds  int32           `json:"interval_seconds"`
	TimeoutSeconds   int32           `json:"timeout_seconds"`
	FailThreshold    int32           `json:"fail_threshold"`
	RecoverThreshold int32           `json:"recover_threshold"`
	LastStatus       string          `json:"last_status"`
	ConsecutiveFail  int32           `json:"consecutive_fail"`
	LastLatencyMS    *int32          `json:"last_latency_ms,omitempty"`
	LastCheckedAt    string          `json:"last_checked_at,omitempty"`
	ProbeIDs         []string        `json:"probe_ids"`
	Heartbeat        []heartbeatBeat `json:"heartbeat"`
	Uptime24h        *float64        `json:"uptime_24h,omitempty"`
	HeartbeatURL     string          `json:"heartbeat_url,omitempty"`
	HeartbeatToken   string          `json:"heartbeat_token,omitempty"`
}

type heartbeatBeat struct {
	OK        bool   `json:"ok"`
	CheckedAt string `json:"checked_at"`
	LatencyMS int32  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

type monitorRequest struct {
	Name             string          `json:"name"`
	Type             string          `json:"type"`
	Spec             json.RawMessage `json:"spec"`
	ServiceID        string          `json:"service_id"`
	Severity         string          `json:"severity"`
	IntervalSeconds  int32           `json:"interval_seconds"`
	TimeoutSeconds   int32           `json:"timeout_seconds"`
	FailThreshold    int32           `json:"fail_threshold"`
	RecoverThreshold int32           `json:"recover_threshold"`
	ProbeIDs         []string        `json:"probe_ids"`
}

type previewTestRequest struct {
	Type      string          `json:"type"`
	Spec      json.RawMessage `json:"spec"`
	ProbeID   string          `json:"probe_id"`
	Timeout   int32           `json:"timeout_seconds"`
	MonitorID string          `json:"monitor_id"`
}

func (s *Server) monitorDetail(r *http.Request, mon sqlc.Monitor) (monitorResponse, error) {
	ids, err := s.queries.ListMonitorProbeIDs(r.Context(), mon.ID)
	if err != nil {
		return monitorResponse{}, err
	}
	probeIDs := make([]string, 0, len(ids))
	for _, id := range ids {
		probeIDs = append(probeIDs, formatUUID(id))
	}
	beats := make([]heartbeatBeat, 0)
	var uptime *float64
	if mon.Type == "heartbeat" {
		rows, err := s.queries.ListRecentHeartbeats(r.Context(), sqlc.ListRecentHeartbeatsParams{MonitorID: mon.ID, Limit: 48})
		if err != nil {
			return monitorResponse{}, err
		}
		beats = make([]heartbeatBeat, 0, len(rows))
		for i := len(rows) - 1; i >= 0; i-- {
			beats = append(beats, heartbeatBeat{
				OK:        true,
				CheckedAt: rows[i].ReceivedAt.Time.UTC().Format(time.RFC3339),
			})
		}
		dayRows, err := s.queries.ListHeartbeatsSince(r.Context(), sqlc.ListHeartbeatsSinceParams{
			MonitorID:  mon.ID,
			ReceivedAt: pgtype.Timestamptz{Time: time.Now().UTC().Add(-24 * time.Hour), Valid: true},
		})
		if err != nil {
			return monitorResponse{}, err
		}
		uptime = heartbeatUptime(dayRows, mon.IntervalSeconds, mon.CreatedAt, time.Now().UTC())
	} else {
		results, err := s.queries.ListRecentMonitorResults(r.Context(), sqlc.ListRecentMonitorResultsParams{MonitorID: mon.ID, Limit: 48})
		if err != nil {
			return monitorResponse{}, err
		}
		beats = make([]heartbeatBeat, 0, len(results))
		for i := len(results) - 1; i >= 0; i-- {
			beats = append(beats, heartbeatBeat{
				OK:        results[i].Ok,
				CheckedAt: results[i].CheckedAt.Time.UTC().Format(time.RFC3339),
				LatencyMS: results[i].LatencyMs,
				Error:     results[i].Error,
			})
		}
		dayResults, err := s.queries.ListMonitorResultsSince(r.Context(), sqlc.ListMonitorResultsSinceParams{
			MonitorID: mon.ID,
			CheckedAt: pgtype.Timestamptz{Time: time.Now().UTC().Add(-24 * time.Hour), Valid: true},
		})
		if err != nil {
			return monitorResponse{}, err
		}
		uptime = uptimeSince(dayResults, time.Now().UTC().Add(-24*time.Hour))
	}
	out := monitorResponse{
		ID:               formatUUID(mon.ID),
		Name:             mon.Name,
		Type:             mon.Type,
		Enabled:          mon.Enabled,
		Spec:             mon.Spec,
		ServiceID:        formatUUID(mon.ServiceID),
		Severity:         mon.Severity,
		IntervalSeconds:  mon.IntervalSeconds,
		TimeoutSeconds:   mon.TimeoutSeconds,
		FailThreshold:    mon.FailThreshold,
		RecoverThreshold: mon.RecoverThreshold,
		LastStatus:       mon.LastStatus,
		ProbeIDs:         probeIDs,
		Heartbeat:        beats,
		Uptime24h:        uptime,
	}
	if mon.LastLatencyMs.Valid {
		v := mon.LastLatencyMs.Int32
		out.LastLatencyMS = &v
	}
	if mon.LastCheckedAt.Valid {
		out.LastCheckedAt = mon.LastCheckedAt.Time.UTC().Format(time.RFC3339)
	}
	// Operator 要把连续失败次数写回 CR status。没有状态行时按 0 处理。
	if st, err := s.queries.GetMonitorState(r.Context(), mon.ID); err == nil {
		out.ConsecutiveFail = st.ConsecutiveFail
	}
	return out, nil
}

func (s *Server) handleListMonitors(w http.ResponseWriter, r *http.Request) {
	page := parsePage(r)
	rows, err := s.queries.ListMonitors(r.Context(), sqlc.ListMonitorsParams{Limit: 1000, Offset: 0})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	status := r.URL.Query().Get("status")
	kind := r.URL.Query().Get("type")
	serviceID := r.URL.Query().Get("service_id")
	filtered := make([]sqlc.Monitor, 0, len(rows))
	for _, row := range rows {
		if status != "" && row.LastStatus != status {
			continue
		}
		if kind != "" && row.Type != kind {
			continue
		}
		if serviceID != "" && formatUUID(row.ServiceID) != serviceID {
			continue
		}
		filtered = append(filtered, row)
	}
	total := int64(len(filtered))
	start := int(page.Offset)
	if start > len(filtered) {
		start = len(filtered)
	}
	end := start + int(page.Limit)
	if end > len(filtered) {
		end = len(filtered)
	}
	out := make([]monitorResponse, 0, end-start)
	for _, row := range filtered[start:end] {
		item, err := s.monitorDetail(r, row)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		out = append(out, item)
	}
	writeList(w, out, page, total)
}

func (s *Server) handleCreateMonitor(w http.ResponseWriter, r *http.Request) {
	var req monitorRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	mon, token, err := s.saveMonitor(r, pgtype.UUID{}, req, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	resp, err := s.monitorDetail(r, mon)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if token != "" {
		resp.HeartbeatToken = token
		resp.HeartbeatURL = "/api/v1/heartbeats/" + token
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) handleGetMonitor(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	mon, err := s.queries.GetMonitor(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	resp, err := s.monitorDetail(r, mon)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleUpdateMonitor(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	var req monitorRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	mon, _, err := s.saveMonitor(r, id, req, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	resp, err := s.monitorDetail(r, mon)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleDeleteMonitor(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	if err := s.queries.ReplaceMonitorProbes(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if err := s.queries.SoftDeleteMonitor(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePauseMonitor(w http.ResponseWriter, r *http.Request) {
	s.setMonitorEnabled(w, r, false)
}

func (s *Server) handleResumeMonitor(w http.ResponseWriter, r *http.Request) {
	s.setMonitorEnabled(w, r, true)
}

func (s *Server) setMonitorEnabled(w http.ResponseWriter, r *http.Request, enabled bool) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	mon, err := s.queries.SetMonitorEnabled(r.Context(), sqlc.SetMonitorEnabledParams{ID: id, Enabled: enabled})
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if enabled {
		_ = s.queries.ResetMonitorProbeStates(r.Context(), id)
	}
	resp, err := s.monitorDetail(r, mon)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleListMonitorResults(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	page := parsePage(r)
	total, err := s.queries.CountMonitorResults(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	rows, err := s.queries.ListMonitorResults(r.Context(), sqlc.ListMonitorResultsParams{MonitorID: id, Limit: page.Limit, Offset: page.Offset})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeList(w, rows, page, total)
}

func (s *Server) handleTestMonitor(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	mon, err := s.queries.GetMonitor(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if mon.Type == "heartbeat" {
		st, _ := s.queries.GetMonitorState(r.Context(), mon.ID)
		ok := st.LastHeartbeatAt.Valid && time.Since(st.LastHeartbeatAt.Time) <= time.Duration(mon.IntervalSeconds)*time.Second
		writeJSON(w, http.StatusOK, monitor.CheckResult{OK: ok})
		return
	}
	ids, err := s.queries.ListMonitorProbeIDs(r.Context(), mon.ID)
	if err != nil || len(ids) == 0 {
		writeError(w, http.StatusConflict, "no_online_probe")
		return
	}
	s.runProbeTest(w, r, ids[0], mon.ID, mon.Type, mon.Spec, mon.TimeoutSeconds)
}

func (s *Server) handlePreviewTestMonitor(w http.ResponseWriter, r *http.Request) {
	var req previewTestRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	probeID, err := parseUUID(req.ProbeID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_probe")
		return
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = 5
	}
	s.runProbeTest(w, r, probeID, pgtype.UUID{}, req.Type, req.Spec, timeout)
}

func (s *Server) runProbeTest(w http.ResponseWriter, r *http.Request, probeID, monitorID pgtype.UUID, kind string, spec []byte, timeout int32) {
	probe, err := s.queries.GetProbe(r.Context(), probeID)
	if err != nil || probe.Status != "online" {
		writeError(w, http.StatusConflict, "no_online_probe")
		return
	}
	reqRow, err := s.queries.CreateProbeTestRequest(r.Context(), sqlc.CreateProbeTestRequestParams{
		ProbeID: probeID, MonitorID: monitorID, MonitorType: kind, Spec: spec, TimeoutSeconds: timeout,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	deadline := time.Now().Add(time.Duration(timeout+2) * time.Second)
	for time.Now().Before(deadline) {
		row, err := s.queries.GetProbeTestRequest(r.Context(), reqRow.ID)
		if err == nil && row.Status == "done" {
			writeJSON(w, http.StatusOK, json.RawMessage(row.Result))
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	writeError(w, http.StatusGatewayTimeout, "test_timeout")
}

func (s *Server) saveMonitor(r *http.Request, id pgtype.UUID, req monitorRequest, creating bool) (sqlc.Monitor, string, error) {
	if req.Name == "" || req.Type == "" || req.ServiceID == "" {
		return sqlc.Monitor{}, "", errors.New("invalid_monitor")
	}
	if req.Severity == "" {
		req.Severity = "P2"
	}
	if req.IntervalSeconds <= 0 {
		req.IntervalSeconds = 30
	}
	if req.TimeoutSeconds <= 0 {
		req.TimeoutSeconds = 5
	}
	if req.FailThreshold <= 0 {
		req.FailThreshold = 3
	}
	if req.RecoverThreshold <= 0 {
		req.RecoverThreshold = 2
	}
	if len(req.Spec) == 0 {
		req.Spec = []byte(`{}`)
	}
	serviceID, err := parseUUID(req.ServiceID)
	if err != nil {
		return sqlc.Monitor{}, "", errors.New("invalid_service")
	}
	if _, err := s.queries.GetService(r.Context(), serviceID); err != nil {
		return sqlc.Monitor{}, "", errors.New("invalid_service")
	}
	var token string
	var tokenHash pgtype.Text
	if creating && req.Type == "heartbeat" {
		plain, hash, err := auth.NewToken()
		if err != nil {
			return sqlc.Monitor{}, "", err
		}
		token = plain
		tokenHash = pgtype.Text{String: hash, Valid: true}
	}
	var mon sqlc.Monitor
	if creating {
		mon, err = s.queries.CreateMonitor(r.Context(), sqlc.CreateMonitorParams{
			Name: req.Name, Type: req.Type, Enabled: true, Spec: req.Spec, ServiceID: serviceID,
			Severity: req.Severity, IntervalSeconds: req.IntervalSeconds, TimeoutSeconds: req.TimeoutSeconds,
			FailThreshold: req.FailThreshold, RecoverThreshold: req.RecoverThreshold, HeartbeatTokenHash: tokenHash,
		})
	} else {
		current, getErr := s.queries.GetMonitor(r.Context(), id)
		if getErr != nil {
			return sqlc.Monitor{}, "", errors.New("not_found")
		}
		mon, err = s.queries.UpdateMonitor(r.Context(), sqlc.UpdateMonitorParams{
			ID: id, Name: req.Name, Type: req.Type, Enabled: current.Enabled, Spec: req.Spec, ServiceID: serviceID,
			Severity: req.Severity, IntervalSeconds: req.IntervalSeconds, TimeoutSeconds: req.TimeoutSeconds,
			FailThreshold: req.FailThreshold, RecoverThreshold: req.RecoverThreshold,
		})
	}
	if err != nil {
		return sqlc.Monitor{}, "", err
	}
	if err := s.queries.ReplaceMonitorProbes(r.Context(), mon.ID); err != nil {
		return sqlc.Monitor{}, "", err
	}
	if req.Type != "heartbeat" {
		for _, raw := range req.ProbeIDs {
			pid, err := parseUUID(raw)
			if err != nil {
				return sqlc.Monitor{}, "", errors.New("invalid_probe")
			}
			if err := s.queries.AddMonitorProbe(r.Context(), sqlc.AddMonitorProbeParams{MonitorID: mon.ID, ProbeID: pid}); err != nil {
				return sqlc.Monitor{}, "", err
			}
		}
	}
	return mon, token, nil
}

func (s *Server) handleHeartbeat(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	mon, err := s.queries.GetMonitorByHeartbeatHash(r.Context(), pgtype.Text{String: auth.HashToken(token), Valid: true})
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if err := s.runtime.RecordHeartbeat(r.Context(), mon); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// heartbeatUptime 按心跳覆盖的时间计算可用率。
// 每次成功心跳覆盖一个检查间隔；窗口从创建时间或 24 小时前起算，避免新监控被全天分母稀释。
func heartbeatUptime(rows []sqlc.Heartbeat, intervalSeconds int32, createdAt pgtype.Timestamptz, now time.Time) *float64 {
	if intervalSeconds <= 0 {
		intervalSeconds = 60
	}
	windowStart := now.Add(-24 * time.Hour)
	if createdAt.Valid && createdAt.Time.After(windowStart) {
		windowStart = createdAt.Time
	}
	window := now.Sub(windowStart)
	if window <= 0 {
		return nil
	}
	interval := time.Duration(intervalSeconds) * time.Second
	type span struct{ start, end time.Time }
	spans := make([]span, 0, len(rows))
	for _, row := range rows {
		if !row.ReceivedAt.Valid {
			continue
		}
		start := row.ReceivedAt.Time
		if start.Before(windowStart) {
			start = windowStart
		}
		end := row.ReceivedAt.Time.Add(interval)
		if end.After(now) {
			end = now
		}
		if end.After(start) {
			spans = append(spans, span{start: start, end: end})
		}
	}
	if len(spans) == 0 {
		return nil
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].start.Before(spans[j].start) })
	covered := time.Duration(0)
	curStart, curEnd := spans[0].start, spans[0].end
	for _, item := range spans[1:] {
		if item.start.After(curEnd) {
			covered += curEnd.Sub(curStart)
			curStart, curEnd = item.start, item.end
			continue
		}
		if item.end.After(curEnd) {
			curEnd = item.end
		}
	}
	covered += curEnd.Sub(curStart)
	value := float64(covered) / float64(window) * 100
	if value > 100 {
		value = 100
	}
	return &value
}

// uptimeSince 计算 cutoff 之后的成功比例。没有样本时返回 nil，页面显示为尚未统计。
func uptimeSince(results []sqlc.MonitorResult, cutoff time.Time) *float64 {
	total := 0
	ok := 0
	for _, row := range results {
		if !row.CheckedAt.Valid || row.CheckedAt.Time.Before(cutoff) {
			continue
		}
		total++
		if row.Ok {
			ok++
		}
	}
	if total == 0 {
		return nil
	}
	value := float64(ok) / float64(total) * 100
	return &value
}
