package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/auth"
	"github.com/jackzhoumg/easy-oncall/internal/monitor"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

type probeRegisterRequest struct {
	Token string `json:"token"`
}

type probeResultItem struct {
	MonitorID string         `json:"monitor_id"`
	OK        bool           `json:"ok"`
	LatencyMS int            `json:"latency_ms"`
	Error     string         `json:"error"`
	Detail    map[string]any `json:"detail"`
	CheckedAt string         `json:"checked_at"`
	TestID    string         `json:"test_id"`
}

type probeResultsRequest struct {
	Results []probeResultItem `json:"results"`
}

func (s *Server) handleProbeRegister(w http.ResponseWriter, r *http.Request) {
	var req probeRegisterRequest
	if err := decodeJSON(r, &req); err != nil || req.Token == "" {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	cred, err := s.queries.GetProbeCredentialByRegisterHash(r.Context(), auth.HashToken(req.Token))
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if cred.RegisteredAt.Valid {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	plain, hash, err := auth.NewToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	_, dummy, err := auth.NewToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if _, err := s.queries.CompleteProbeRegistration(r.Context(), sqlc.CompleteProbeRegistrationParams{
		ProbeID: cred.ProbeID, CredentialHash: pgtype.Text{String: hash, Valid: true}, RegisterTokenHash: dummy,
	}); err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	probe, err := s.queries.MarkProbeHeartbeat(r.Context(), sqlc.MarkProbeHeartbeatParams{
		ID: cred.ProbeID, LastHeartbeatAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"probe_id":              formatUUID(probe.ID),
		"credential":            plain,
		"allow_private_targets": probe.AllowPrivateTargets,
	})
}

func (s *Server) handleProbeJobs(w http.ResponseWriter, r *http.Request) {
	probe, ok := s.authenticateProbe(w, r)
	if !ok {
		return
	}
	mons, err := s.queries.ListProbeMonitors(r.Context(), probe.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	tests, err := s.queries.ListPendingProbeTests(r.Context(), probe.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	monitorJobs := make([]map[string]any, 0, len(mons))
	for _, mon := range mons {
		item := map[string]any{
			"id":               formatUUID(mon.ID),
			"type":             mon.Type,
			"spec":             json.RawMessage(mon.Spec),
			"interval_seconds": mon.IntervalSeconds,
			"timeout_seconds":  mon.TimeoutSeconds,
		}
		// Probe 按自己上次检查时间决定是否到期。时间必须是 RFC3339 字符串，
		// 不能直接丢 pgtype.Timestamptz，否则 Probe 解 JSON 会失败并停止检查。
		if st, err := s.queries.GetMonitorProbeState(r.Context(), sqlc.GetMonitorProbeStateParams{MonitorID: mon.ID, ProbeID: probe.ID}); err == nil && st.LastCheckedAt.Valid {
			item["last_checked_at"] = st.LastCheckedAt.Time.UTC().Format(time.RFC3339Nano)
		}
		monitorJobs = append(monitorJobs, item)
	}
	testJobs := make([]map[string]any, 0, len(tests))
	for _, test := range tests {
		testJobs = append(testJobs, map[string]any{
			"id":              formatUUID(test.ID),
			"type":            test.MonitorType,
			"spec":            json.RawMessage(test.Spec),
			"timeout_seconds": test.TimeoutSeconds,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"allow_private_targets": probe.AllowPrivateTargets,
		"monitors":              monitorJobs,
		"tests":                 testJobs,
	})
}

func (s *Server) handleProbeResults(w http.ResponseWriter, r *http.Request) {
	probe, ok := s.authenticateProbe(w, r)
	if !ok {
		return
	}
	var req probeResultsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	for _, item := range req.Results {
		if item.TestID != "" {
			id, err := parseUUID(item.TestID)
			if err != nil {
				continue
			}
			payload, _ := json.Marshal(monitor.CheckResult{OK: item.OK, LatencyMS: item.LatencyMS, Error: item.Error, Detail: item.Detail})
			_, _ = s.queries.FinishProbeTest(r.Context(), sqlc.FinishProbeTestParams{ID: id, Result: payload})
			continue
		}
		monitorID, err := parseUUID(item.MonitorID)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_monitor")
			return
		}
		checkedAt := time.Now().UTC()
		if item.CheckedAt != "" {
			if ts, err := time.Parse(time.RFC3339Nano, item.CheckedAt); err == nil {
				checkedAt = ts.UTC()
			}
		}
		if err := s.runtime.RecordResult(r.Context(), monitorID, probe.ID, monitor.CheckResult{
			OK: item.OK, LatencyMS: item.LatencyMS, Error: item.Error, Detail: item.Detail,
		}, checkedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "accepted"})
}

func (s *Server) handleProbeHeartbeat(w http.ResponseWriter, r *http.Request) {
	probe, ok := s.authenticateProbe(w, r)
	if !ok {
		return
	}
	wasOffline := probe.Status != "online"
	updated, err := s.queries.MarkProbeHeartbeat(r.Context(), sqlc.MarkProbeHeartbeatParams{
		ID: probe.ID, LastHeartbeatAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if wasOffline {
		_ = s.runtime.RecoverProbe(r.Context(), updated)
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) authenticateProbe(w http.ResponseWriter, r *http.Request) (sqlc.Probe, bool) {
	authz := strings.TrimSpace(r.Header.Get("Authorization"))
	const prefix = "Bearer "
	if len(authz) < len(prefix) || !strings.EqualFold(authz[:len(prefix)], prefix) {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return sqlc.Probe{}, false
	}
	token := strings.TrimSpace(authz[len(prefix):])
	cred, err := s.queries.GetProbeCredentialByHash(r.Context(), pgtype.Text{String: auth.HashToken(token), Valid: true})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return sqlc.Probe{}, false
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return sqlc.Probe{}, false
	}
	probe, err := s.queries.GetProbe(r.Context(), cred.ProbeID)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return sqlc.Probe{}, false
	}
	return probe, true
}
