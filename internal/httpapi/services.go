package httpapi

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

type serviceResponse struct {
	ID                     string   `json:"id"`
	Name                   string   `json:"name"`
	EscalationPolicyID     string   `json:"escalation_policy_id"`
	AggregateWindowSeconds int32    `json:"aggregate_window_seconds"`
	IgnoreLabels           []string `json:"ignore_labels"`
}

type serviceRequest struct {
	Name                   string   `json:"name"`
	EscalationPolicyID     string   `json:"escalation_policy_id"`
	AggregateWindowSeconds int32    `json:"aggregate_window_seconds"`
	IgnoreLabels           []string `json:"ignore_labels"`
}

func serviceDetail(svc sqlc.Service) serviceResponse {
	labels := svc.IgnoreLabels
	if labels == nil {
		labels = []string{}
	}
	return serviceResponse{
		ID:                     formatUUID(svc.ID),
		Name:                   svc.Name,
		EscalationPolicyID:     formatUUID(svc.EscalationPolicyID),
		AggregateWindowSeconds: svc.AggregateWindowSeconds,
		IgnoreLabels:           labels,
	}
}

func (s *Server) handleListServices(w http.ResponseWriter, r *http.Request) {
	page := parsePage(r)
	total, err := s.queries.CountServices(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	services, err := s.queries.ListServices(r.Context(), sqlc.ListServicesParams{Limit: page.Limit, Offset: page.Offset})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	out := make([]serviceResponse, 0, len(services))
	for _, svc := range services {
		out = append(out, serviceDetail(svc))
	}
	writeList(w, out, page, total)
}

func (s *Server) resolvePolicyID(r *http.Request, raw string) (sqlc.EscalationPolicy, error) {
	id, err := parseUUID(raw)
	if err != nil {
		return sqlc.EscalationPolicy{}, err
	}
	return s.queries.GetEscalationPolicy(r.Context(), id)
}

func (s *Server) handleCreateService(w http.ResponseWriter, r *http.Request) {
	var req serviceRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	if req.Name == "" || req.EscalationPolicyID == "" {
		writeError(w, http.StatusBadRequest, "invalid_service")
		return
	}
	policy, err := s.resolvePolicyID(r, req.EscalationPolicyID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusBadRequest, "invalid_escalation_policy")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_escalation_policy")
		return
	}
	window := req.AggregateWindowSeconds
	if window <= 0 {
		window = 300
	}
	labels := req.IgnoreLabels
	if labels == nil {
		labels = []string{}
	}
	svc, err := s.queries.CreateService(r.Context(), sqlc.CreateServiceParams{
		Name:                   req.Name,
		EscalationPolicyID:     policy.ID,
		AggregateWindowSeconds: window,
		IgnoreLabels:           labels,
	})
	if err != nil {
		if isUniqueViolation(err) {
			writeError(w, http.StatusConflict, "conflict")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusCreated, serviceDetail(svc))
}

func (s *Server) handleGetService(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	svc, err := s.queries.GetService(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, serviceDetail(svc))
}

func (s *Server) handleUpdateService(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	existing, err := s.queries.GetService(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	var req serviceRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	name := req.Name
	if name == "" {
		name = existing.Name
	}
	if existing.Name == unroutedServiceName && name != unroutedServiceName {
		writeError(w, http.StatusConflict, "conflict")
		return
	}
	policyID := existing.EscalationPolicyID
	if req.EscalationPolicyID != "" {
		policy, err := s.resolvePolicyID(r, req.EscalationPolicyID)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_escalation_policy")
			return
		}
		policyID = policy.ID
	}
	if existing.Name == unroutedServiceName {
		adminPolicy, err := s.queries.GetEscalationPolicyByName(r.Context(), adminOnlyPolicyName)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		if policyID != adminPolicy.ID {
			writeError(w, http.StatusConflict, "conflict")
			return
		}
	}
	window := req.AggregateWindowSeconds
	if window <= 0 {
		window = existing.AggregateWindowSeconds
	}
	labels := req.IgnoreLabels
	if labels == nil {
		labels = existing.IgnoreLabels
	}
	svc, err := s.queries.UpdateService(r.Context(), sqlc.UpdateServiceParams{
		ID:                     id,
		Name:                   name,
		EscalationPolicyID:     policyID,
		AggregateWindowSeconds: window,
		IgnoreLabels:           labels,
	})
	if err != nil {
		if isUniqueViolation(err) {
			writeError(w, http.StatusConflict, "conflict")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, serviceDetail(svc))
}

func (s *Server) handleDeleteService(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	svc, err := s.queries.GetService(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if svc.Name == unroutedServiceName {
		writeError(w, http.StatusConflict, "conflict")
		return
	}
	openCount, err := s.queries.CountOpenIncidentsByService(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	enabledCount, err := s.queries.CountEnabledIntegrationsByService(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if openCount > 0 || enabledCount > 0 {
		writeError(w, http.StatusConflict, "conflict")
		return
	}

	incidentCount, err := s.queries.CountIncidentsByService(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	alertCount, err := s.queries.CountAlertsByService(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	integrationCount, err := s.queries.CountIntegrationsByService(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	silenceCount, err := s.queries.CountSilencesByService(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if incidentCount > 0 || alertCount > 0 || integrationCount > 0 || silenceCount > 0 {
		writeError(w, http.StatusConflict, "conflict")
		return
	}

	if err := s.queries.DeleteService(r.Context(), id); err != nil {
		if isForeignKeyViolation(err) {
			writeError(w, http.StatusConflict, "conflict")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
