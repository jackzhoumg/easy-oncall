package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

// escalationStepRequest 是升级策略中的一级：等多久、通知谁。TargetType 为 user / team / schedule。
type escalationStepRequest struct {
	StepOrder   int32  `json:"step_order"`
	WaitSeconds int32  `json:"wait_seconds"`
	TargetType  string `json:"target_type"`
	TargetID    string `json:"target_id"`
}

// escalationStepResponse 是升级步骤的 JSON 形态。
type escalationStepResponse struct {
	ID          string `json:"id"`
	StepOrder   int32  `json:"step_order"`
	WaitSeconds int32  `json:"wait_seconds"`
	TargetType  string `json:"target_type"`
	TargetID    string `json:"target_id"`
}

// escalationPolicyRequest 是创建/更新升级策略的请求。
// AckTimeoutSeconds 是认领后多久提醒；AckEscalateSeconds 是提醒后多久升到最后一级。
type escalationPolicyRequest struct {
	Name               string                  `json:"name"`
	AckTimeoutSeconds  int32                   `json:"ack_timeout_seconds"`
	AckEscalateSeconds int32                   `json:"ack_escalate_seconds"`
	LoopLastLevel      *bool                   `json:"loop_last_level"`
	AppChannelID       *string                 `json:"app_channel_id"`
	GroupChannelID     *string                 `json:"group_channel_id"`
	NotifyDelaySeconds *int32                  `json:"notify_delay_seconds"`
	MessageTemplate    *string                 `json:"message_template"`
	Steps              []escalationStepRequest `json:"steps"`
}

// escalationPolicyResponse 是升级策略及其步骤、通知渠道。
type escalationPolicyResponse struct {
	ID                 string                   `json:"id"`
	Name               string                   `json:"name"`
	AckTimeoutSeconds  int32                    `json:"ack_timeout_seconds"`
	AckEscalateSeconds int32                    `json:"ack_escalate_seconds"`
	LoopLastLevel      bool                     `json:"loop_last_level"`
	AppChannelID       string                   `json:"app_channel_id,omitempty"`
	GroupChannelID     string                   `json:"group_channel_id,omitempty"`
	NotifyDelaySeconds int32                    `json:"notify_delay_seconds"`
	MessageTemplate    string                   `json:"message_template,omitempty"`
	Steps              []escalationStepResponse `json:"steps"`
}

// validTargetType 升级目标只能是用户、团队或排班。
func validTargetType(t string) bool {
	return t == "user" || t == "team" || t == "schedule"
}

// policyWithSteps 组装策略响应，附带全部升级步骤。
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
		NotifyDelaySeconds: policy.NotifyDelaySeconds,
		MessageTemplate:    policy.MessageTemplate,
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

// validateSteps 校验升级步骤：至少一级、step_order 不重复、目标类型只能是 user/team/schedule，且目标必须存在。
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

// insertSteps 写入升级步骤。wait_seconds 未填时默认 300 秒。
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

// policyDefaults 给未填写的超时和循环开关补默认值：认领超时 30 分钟，再升级 15 分钟，默认允许最后一级循环。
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

// handleListEscalationPolicies 分页列出升级策略及步骤。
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

// handleCreateEscalationPolicy 创建升级策略。策略、步骤、渠道绑定放在同一事务里。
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
	// 先校验步骤合法，再开事务写入策略和步骤。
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
	delay := int32(0)
	if req.NotifyDelaySeconds != nil && *req.NotifyDelaySeconds > 0 {
		delay = *req.NotifyDelaySeconds
	}
	template := ""
	if req.MessageTemplate != nil {
		template = strings.TrimSpace(*req.MessageTemplate)
	}
	if delay > 0 || template != "" {
		policy, err = q.UpdateEscalationPolicy(r.Context(), sqlc.UpdateEscalationPolicyParams{
			ID:                 policy.ID,
			Name:               policy.Name,
			AckTimeoutSeconds:  policy.AckTimeoutSeconds,
			AckEscalateSeconds: policy.AckEscalateSeconds,
			LoopLastLevel:      policy.LoopLastLevel,
			NotifyDelaySeconds: delay,
			MessageTemplate:    template,
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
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

// handleGetEscalationPolicy 返回单个升级策略及步骤。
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

// handleUpdateEscalationPolicy 更新策略。内置 admin-only 策略不允许改名，步骤也由系统维护。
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
	// 内置策略是兜底通知路径，禁止改名，避免运维找不到它。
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
	delay := existing.NotifyDelaySeconds
	if req.NotifyDelaySeconds != nil && *req.NotifyDelaySeconds >= 0 {
		delay = *req.NotifyDelaySeconds
	}
	template := existing.MessageTemplate
	if req.MessageTemplate != nil {
		template = strings.TrimSpace(*req.MessageTemplate)
	}
	policy, err := q.UpdateEscalationPolicy(r.Context(), sqlc.UpdateEscalationPolicyParams{
		ID:                 id,
		Name:               name,
		AckTimeoutSeconds:  ackTimeout,
		AckEscalateSeconds: ackEscalate,
		LoopLastLevel:      loop,
		NotifyDelaySeconds: delay,
		MessageTemplate:    template,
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
		// 内置策略的步骤固定为“通知当前 admin”，更新时由系统重写，不接受客户端 steps。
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
		// 普通策略更新步骤时先删后插，保证 step_order 与请求一致。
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

// applyPolicyChannels 绑定应用渠道和群渠道。应用渠道必须是 wecom_app / feishu_app，群渠道必须是对应机器人。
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

// handleDeleteEscalationPolicy 禁止删除内置策略；仍被服务引用时返回 409，避免服务失去升级路径。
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
	rules, err := s.queries.CountServiceEscalationRulesByPolicy(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if rules > 0 {
		writeError(w, http.StatusConflict, "conflict")
		return
	}
	if err := s.queries.DeleteEscalationPolicy(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
