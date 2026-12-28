package httpapi

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

type escalationStepRequest struct {
	StepOrder   int32  `json:"step_order"`
	WaitSeconds int32  `json:"wait_seconds"`
	TargetType  string `json:"target_type"`
	TargetID    string `json:"target_id"`
}

type escalationStepResponse struct {
	ID          string `json:"id"`
	StepOrder   int32  `json:"step_order"`
	WaitSeconds int32  `json:"wait_seconds"`
	TargetType  string `json:"target_type"`
	TargetID    string `json:"target_id"`
}

type escalationPolicyRequest struct {
	Name               string                  `json:"name"`
	AckTimeoutSeconds  int32                   `json:"ack_timeout_seconds"`
	AckEscalateSeconds int32                   `json:"ack_escalate_seconds"`
	LoopLastLevel      *bool                   `json:"loop_last_level"`
	AppChannelID       *string                 `json:"app_channel_id"`
	GroupChannelID     *string                 `json:"group_channel_id"`
	Steps              []escalationStepRequest `json:"steps"`
}

type escalationPolicyResponse struct {
	ID                 string                   `json:"id"`
	Name               string                   `json:"name"`
	AckTimeoutSeconds  int32                    `json:"ack_timeout_seconds"`
	AckEscalateSeconds int32                    `json:"ack_escalate_seconds"`
	LoopLastLevel      bool                     `json:"loop_last_level"`
	AppChannelID       string                   `json:"app_channel_id,omitempty"`
	GroupChannelID     string                   `json:"group_channel_id,omitempty"`
	Steps              []escalationStepResponse `json:"steps"`
}

func validTargetType(t string) bool {
	return t == "user" || t == "team" || t == "schedule"
}

func (s *Server) policyWithSteps(r *http.Request, policy sqlc.EscalationPolicy) (escalationPolicyResponse, error) {
	steps, err := s.queries.ListEscalationSteps(r.Context(), policy.ID)
	if err != nil {
		return escalationPolicyResponse{}, err
	}
	out := make([]escalationStepResponse, 0, len(steps))
	for _, step := range steps {
		out = append(out, escalationStepResponse{
			ID:          formatUUID(step.ID),
			StepOrder:   step.StepOrder,
			WaitSeconds: step.WaitSeconds,
			TargetType:  step.TargetType,
			TargetID:    formatUUID(step.TargetID),
		})
	}
	resp := escalationPolicyResponse{
		ID:                 formatUUID(policy.ID),
		Name:               policy.Name,
		AckTimeoutSeconds:  policy.AckTimeoutSeconds,
		AckEscalateSeconds: policy.AckEscalateSeconds,
		LoopLastLevel:      policy.LoopLastLevel,
		Steps:              out,
	}
	if policy.AppChannelID.Valid {
		resp.AppChannelID = formatUUID(policy.AppChannelID)
	}
	if policy.GroupChannelID.Valid {
		resp.GroupChannelID = formatUUID(policy.GroupChannelID)
	}
	return resp, nil
}

func (s *Server) validateSteps(r *http.Request, q *sqlc.Queries, steps []escalationStepRequest) error {
	if len(steps) == 0 {
		return errInvalidSteps
	}
	seen := map[int32]struct{}{}
	for _, step := range steps {
		if step.StepOrder <= 0 || !validTargetType(step.TargetType) {
			return errInvalidSteps
		}
		if _, ok := seen[step.StepOrder]; ok {
			return errInvalidSteps
		}
		seen[step.StepOrder] = struct{}{}
		targetID, err := parseUUID(step.TargetID)
		if err != nil {
			return errInvalidSteps
		}
		switch step.TargetType {
		case "user":
			if _, err := q.GetUserByID(r.Context(), targetID); err != nil {
				return errInvalidSteps
			}
		case "team":
			if _, err := q.GetTeam(r.Context(), targetID); err != nil {
				return errInvalidSteps
			}
		case "schedule":
			if _, err := q.GetSchedule(r.Context(), targetID); err != nil {
				return errInvalidSteps
			}
		}
	}
	return nil
}

var errInvalidSteps = errors.New("invalid steps")

func (s *Server) insertSteps(r *http.Request, q *sqlc.Queries, policyID pgtype.UUID, steps []escalationStepRequest) error {
	for _, step := range steps {
		wait := step.WaitSeconds
		if wait <= 0 {
			wait = 300
		}
		targetID, err := parseUUID(step.TargetID)
		if err != nil {
			return err
		}
		if _, err := q.CreateEscalationStep(r.Context(), sqlc.CreateEscalationStepParams{
			PolicyID:    policyID,
			StepOrder:   step.StepOrder,
			WaitSeconds: wait,
			TargetType:  step.TargetType,
			TargetID:    targetID,
		}); err != nil {
			return err
		}
	}
	return nil
}

func policyDefaults(req escalationPolicyRequest) (ackTimeout, ackEscalate int32, loop bool) {
	ackTimeout = req.AckTimeoutSeconds
	if ackTimeout <= 0 {
		ackTimeout = 1800
	}
	ackEscalate = req.AckEscalateSeconds
	if ackEscalate <= 0 {
		ackEscalate = 900
	}
	loop = true
	if req.LoopLastLevel != nil {
		loop = *req.LoopLastLevel
	}
	return ackTimeout, ackEscalate, loop
}

func (s *Server) handleListEscalationPolicies(w http.ResponseWriter, r *http.Request) {
	page := parsePage(r)
	total, err := s.queries.CountEscalationPolicies(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	policies, err := s.queries.ListEscalationPolicies(r.Context(), sqlc.ListEscalationPoliciesParams{Limit: page.Limit, Offset: page.Offset})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	out := make([]escalationPolicyResponse, 0, len(policies))
	for _, policy := range policies {
		item, err := s.policyWithSteps(r, policy)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		out = append(out, item)
	}
	writeList(w, out, page, total)
}

func (s *Server) handleCreateEscalationPolicy(w http.ResponseWriter, r *http.Request) {
	var req escalationPolicyRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "invalid_policy")
		return
	}
	if err := s.validateSteps(r, s.queries, req.Steps); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_steps")
		return
	}
	ackTimeout, ackEscalate, loop := policyDefaults(req)

	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	defer tx.Rollback(r.Context())
	q := s.queries.WithTx(tx)
	policy, err := q.CreateEscalationPolicy(r.Context(), sqlc.CreateEscalationPolicyParams{
		Name:               req.Name,
		AckTimeoutSeconds:  ackTimeout,
		AckEscalateSeconds: ackEscalate,
		LoopLastLevel:      loop,
	})
	if err != nil {
		if isUniqueViolation(err) {
			writeError(w, http.StatusConflict, "conflict")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if err := s.insertSteps(r, q, policy.ID, req.Steps); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	policy, err = s.applyPolicyChannels(r, q, policy, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_channel")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	resp, err := s.policyWithSteps(r, policy)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) handleGetEscalationPolicy(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	policy, err := s.queries.GetEscalationPolicy(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	resp, err := s.policyWithSteps(r, policy)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleUpdateEscalationPolicy(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	existing, err := s.queries.GetEscalationPolicy(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	var req escalationPolicyRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	name := req.Name
	if name == "" {
		name = existing.Name
	}
	if existing.Builtin && name != adminOnlyPolicyName {
		writeError(w, http.StatusConflict, "conflict")
		return
	}
	if existing.Builtin {
		name = adminOnlyPolicyName
	}
	if !existing.Builtin && req.Steps != nil {
		if err := s.validateSteps(r, s.queries, req.Steps); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_steps")
			return
		}
	}
	ackTimeout := existing.AckTimeoutSeconds
	if req.AckTimeoutSeconds > 0 {
		ackTimeout = req.AckTimeoutSeconds
	}
	ackEscalate := existing.AckEscalateSeconds
	if req.AckEscalateSeconds > 0 {
		ackEscalate = req.AckEscalateSeconds
	}
	loop := existing.LoopLastLevel
	if req.LoopLastLevel != nil {
		loop = *req.LoopLastLevel
	}

	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	defer tx.Rollback(r.Context())
	q := s.queries.WithTx(tx)
	policy, err := q.UpdateEscalationPolicy(r.Context(), sqlc.UpdateEscalationPolicyParams{
		ID:                 id,
		Name:               name,
		AckTimeoutSeconds:  ackTimeout,
		AckEscalateSeconds: ackEscalate,
		LoopLastLevel:      loop,
	})
	if err != nil {
		if isUniqueViolation(err) {
			writeError(w, http.StatusConflict, "conflict")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if existing.Builtin {
		admin, err := s.currentNotifyAdmin(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		if err := s.ensureAdminOnlyPolicy(r.Context(), q, id, admin); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
	} else if req.Steps != nil {
		if err := q.DeleteEscalationSteps(r.Context(), id); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		if err := s.insertSteps(r, q, id, req.Steps); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
	}
	policy, err = s.applyPolicyChannels(r, q, policy, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_channel")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	resp, err := s.policyWithSteps(r, policy)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) applyPolicyChannels(r *http.Request, q *sqlc.Queries, policy sqlc.EscalationPolicy, req escalationPolicyRequest) (sqlc.EscalationPolicy, error) {
	if req.AppChannelID == nil && req.GroupChannelID == nil {
		return policy, nil
	}
	appID := policy.AppChannelID
	groupID := policy.GroupChannelID
	if req.AppChannelID != nil {
		parsed, err := parseOptionalChannelID(*req.AppChannelID)
		if err != nil {
			return sqlc.EscalationPolicy{}, err
		}
		if parsed.Valid {
			ch, err := q.GetNotificationChannel(r.Context(), parsed)
			if err != nil {
				return sqlc.EscalationPolicy{}, err
			}
			if ch.Type != "wecom_app" && ch.Type != "feishu_app" {
				return sqlc.EscalationPolicy{}, errInvalidSteps
			}
		}
		appID = parsed
	}
	if req.GroupChannelID != nil {
		parsed, err := parseOptionalChannelID(*req.GroupChannelID)
		if err != nil {
			return sqlc.EscalationPolicy{}, err
		}
		if parsed.Valid {
			ch, err := q.GetNotificationChannel(r.Context(), parsed)
			if err != nil {
				return sqlc.EscalationPolicy{}, err
			}
			if ch.Type != "wecom_bot" && ch.Type != "feishu_bot" {
				return sqlc.EscalationPolicy{}, errInvalidSteps
			}
		}
		groupID = parsed
	}
	return q.UpdateEscalationPolicyChannels(r.Context(), sqlc.UpdateEscalationPolicyChannelsParams{
		ID:             policy.ID,
		AppChannelID:   appID,
		GroupChannelID: groupID,
	})
}

func (s *Server) handleDeleteEscalationPolicy(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	policy, err := s.queries.GetEscalationPolicy(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if policy.Builtin || policy.Name == adminOnlyPolicyName {
		writeError(w, http.StatusConflict, "conflict")
		return
	}
	n, err := s.queries.CountServicesByPolicy(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if n > 0 {
		writeError(w, http.StatusConflict, "conflict")
		return
	}
	if err := s.queries.DeleteEscalationPolicy(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
