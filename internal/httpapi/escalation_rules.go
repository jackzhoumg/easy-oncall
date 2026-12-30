package httpapi

import (
	"net/http"
	"strings"

	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

type escalationRuleRequest struct {
	PolicyID        string               `json:"policy_id"`
	Priority        int32                `json:"priority"`
	MatchSeverities []string             `json:"match_severities"`
	MatchLabels     []integrationMatcher `json:"match_labels"`
	HoursStart      string               `json:"hours_start"`
	HoursEnd        string               `json:"hours_end"`
}

type escalationRuleResponse struct {
	ID              string               `json:"id"`
	PolicyID        string               `json:"policy_id"`
	Priority        int32                `json:"priority"`
	MatchSeverities []string             `json:"match_severities"`
	MatchLabels     []integrationMatcher `json:"match_labels"`
	HoursStart      string               `json:"hours_start,omitempty"`
	HoursEnd        string               `json:"hours_end,omitempty"`
}

func ruleDetail(row sqlc.ServiceEscalationRule) escalationRuleResponse {
	resp := escalationRuleResponse{
		ID:              formatUUID(row.ID),
		PolicyID:        formatUUID(row.PolicyID),
		Priority:        row.Priority,
		MatchSeverities: row.MatchSeverities,
		MatchLabels:     decodeMatchers(row.MatchLabels),
	}
	if resp.MatchSeverities == nil {
		resp.MatchSeverities = []string{}
	}
	if row.HoursStart.Valid {
		resp.HoursStart = row.HoursStart.String
	}
	if row.HoursEnd.Valid {
		resp.HoursEnd = row.HoursEnd.String
	}
	return resp
}

func (s *Server) handleListServiceEscalationRules(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	if _, err := s.queries.GetService(r.Context(), id); err != nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	rows, err := s.queries.ListServiceEscalationRules(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	out := make([]escalationRuleResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, ruleDetail(row))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) handlePutServiceEscalationRules(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	if _, err := s.queries.GetService(r.Context(), id); err != nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	var req struct {
		Items []escalationRuleRequest `json:"items"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	params := make([]sqlc.CreateServiceEscalationRuleParams, 0, len(req.Items))
	for _, item := range req.Items {
		policyID, err := parseUUID(strings.TrimSpace(item.PolicyID))
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_policy")
			return
		}
		if _, err := s.queries.GetEscalationPolicy(r.Context(), policyID); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_policy")
			return
		}
		severities := item.MatchSeverities
		if severities == nil {
			severities = []string{}
		}
		params = append(params, sqlc.CreateServiceEscalationRuleParams{
			ServiceID:       id,
			PolicyID:        policyID,
			Priority:        item.Priority,
			MatchSeverities: severities,
			MatchLabels:     encodeJSON(item.MatchLabels, "[]"),
			HoursStart:      optionalText(strings.TrimSpace(item.HoursStart)),
			HoursEnd:        optionalText(strings.TrimSpace(item.HoursEnd)),
		})
	}
	out := make([]escalationRuleResponse, 0, len(params))
	if err := s.withTx(r.Context(), func(q *sqlc.Queries) error {
		if err := q.DeleteServiceEscalationRules(r.Context(), id); err != nil {
			return err
		}
		for _, item := range params {
			created, err := q.CreateServiceEscalationRule(r.Context(), item)
			if err != nil {
				return err
			}
			out = append(out, ruleDetail(created))
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}
