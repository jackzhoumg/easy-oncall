package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackzhoumg/easy-oncall/internal/auth"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

type probeResponse struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	Location            string `json:"location"`
	AllowPrivateTargets bool   `json:"allow_private_targets"`
	Status              string `json:"status"`
	LastHeartbeatAt     string `json:"last_heartbeat_at,omitempty"`
	MonitorCount        int64  `json:"monitor_count"`
	RegisterToken       string `json:"register_token,omitempty"`
	InstallCommand      string `json:"install_command,omitempty"`
}

type probeRequest struct {
	Name                string `json:"name"`
	Location            string `json:"location"`
	AllowPrivateTargets *bool  `json:"allow_private_targets"`
}

func probeDetail(p sqlc.Probe, monitorCount int64) probeResponse {
	out := probeResponse{
		ID:                  formatUUID(p.ID),
		Name:                p.Name,
		Location:            p.Location,
		AllowPrivateTargets: p.AllowPrivateTargets,
		Status:              p.Status,
		MonitorCount:        monitorCount,
	}
	if p.LastHeartbeatAt.Valid {
		out.LastHeartbeatAt = p.LastHeartbeatAt.Time.UTC().Format(time.RFC3339)
	}
	if p.LastHeartbeatAt.Valid && time.Since(p.LastHeartbeatAt.Time) > 3*time.Minute {
		out.Status = "offline"
	}
	return out
}

func (s *Server) handleListProbes(w http.ResponseWriter, r *http.Request) {
	page := parsePage(r)
	total, err := s.queries.CountProbes(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	rows, err := s.queries.ListProbes(r.Context(), sqlc.ListProbesParams{Limit: page.Limit, Offset: page.Offset})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	out := make([]probeResponse, 0, len(rows))
	for _, row := range rows {
		count, _ := s.queries.CountProbeMonitors(r.Context(), row.ID)
		out = append(out, probeDetail(row, count))
	}
	writeList(w, out, page, total)
}

func (s *Server) handleCreateProbe(w http.ResponseWriter, r *http.Request) {
	var req probeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	if req.Name == "" || (req.Location != "internal" && req.Location != "external") {
		writeError(w, http.StatusBadRequest, "invalid_probe")
		return
	}
	allowPrivate := req.Location == "internal"
	if req.AllowPrivateTargets != nil {
		allowPrivate = *req.AllowPrivateTargets
	}
	probe, token, err := s.createProbeWithToken(r, req.Name, req.Location, allowPrivate)
	if err != nil {
		if isUniqueViolation(err) {
			writeError(w, http.StatusConflict, "conflict")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	resp := probeDetail(probe, 0)
	resp.RegisterToken = token
	resp.InstallCommand = probeInstallCommand(token)
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) handleGetProbe(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	probe, err := s.queries.GetProbe(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	count, _ := s.queries.CountProbeMonitors(r.Context(), probe.ID)
	writeJSON(w, http.StatusOK, probeDetail(probe, count))
}

func (s *Server) handleUpdateProbe(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	var req probeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	current, err := s.queries.GetProbe(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if req.Name == "" {
		req.Name = current.Name
	}
	if req.Location == "" {
		req.Location = current.Location
	}
	allow := current.AllowPrivateTargets
	if req.AllowPrivateTargets != nil {
		allow = *req.AllowPrivateTargets
	}
	updated, err := s.queries.UpdateProbe(r.Context(), sqlc.UpdateProbeParams{
		ID: id, Name: req.Name, Location: req.Location, AllowPrivateTargets: allow,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	count, _ := s.queries.CountProbeMonitors(r.Context(), updated.ID)
	writeJSON(w, http.StatusOK, probeDetail(updated, count))
}

func (s *Server) handleDeleteProbe(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	if err := s.queries.DeleteProbe(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) createProbeWithToken(r *http.Request, name, location string, allowPrivate bool) (sqlc.Probe, string, error) {
	probe, err := s.queries.CreateProbe(r.Context(), sqlc.CreateProbeParams{
		Name: name, Location: location, AllowPrivateTargets: allowPrivate,
	})
	if err != nil {
		return sqlc.Probe{}, "", err
	}
	plain, hash, err := auth.NewToken()
	if err != nil {
		return sqlc.Probe{}, "", err
	}
	if err := s.queries.CreateProbeCredential(r.Context(), sqlc.CreateProbeCredentialParams{
		ProbeID: probe.ID, RegisterTokenHash: hash,
	}); err != nil {
		return sqlc.Probe{}, "", err
	}
	return probe, plain, nil
}

// handleRotateProbeRegisterToken 给尚未注册的 Probe 换发一次性注册令牌。
// Operator 重启后如果 Secret 丢了，可以重新拿到令牌，而不必删掉平台上的 Probe。
func (s *Server) handleRotateProbeRegisterToken(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	probe, err := s.queries.GetProbe(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	cred, err := s.queries.GetProbeCredential(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if cred.RegisteredAt.Valid {
		writeError(w, http.StatusConflict, "already_registered")
		return
	}
	plain, hash, err := auth.NewToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if _, err := s.queries.RotateProbeRegisterToken(r.Context(), sqlc.RotateProbeRegisterTokenParams{
		ProbeID: id, RegisterTokenHash: hash,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	resp := probeDetail(probe, 0)
	resp.RegisterToken = plain
	resp.InstallCommand = probeInstallCommand(plain)
	writeJSON(w, http.StatusOK, resp)
}

func probeInstallCommand(token string) string {
	base := os.Getenv("EASYONCALL_PUBLIC_URL")
	if base == "" {
		base = "http://127.0.0.1:8080"
	}
	return fmt.Sprintf("docker run --rm --cap-add NET_RAW -e EASYONCALL_API_URL=%s -e EASYONCALL_PROBE_REGISTER_TOKEN=%s easy-oncall-probe", base, token)
}
