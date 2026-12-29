package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/auth"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

// userDetailResponse 是用户详情。不返回密码哈希。IM 绑定字段用于发应用消息和识别卡片操作人。
type userDetailResponse struct {
	ID           string `json:"id"`
	Username     string `json:"username"`
	Role         string `json:"role"`
	DisplayName  string `json:"display_name"`
	WecomUserid  string `json:"wecom_userid,omitempty"`
	FeishuOpenID string `json:"feishu_open_id,omitempty"`
	Phone        string `json:"phone,omitempty"`
	Email        string `json:"email,omitempty"`
}

// createUserRequest 是创建用户请求。密码只在创建时传入，入库前会 bcrypt 哈希。
type createUserRequest struct {
	Username     string `json:"username"`
	Password     string `json:"password"`
	DisplayName  string `json:"display_name"`
	Role         string `json:"role"`
	WecomUserid  string `json:"wecom_userid"`
	FeishuOpenID string `json:"feishu_open_id"`
	Phone        string `json:"phone"`
	Email        string `json:"email"`
}

// updateUserRequest 是更新用户请求。空字段表示不改；Password 非空时单独更新哈希。
type updateUserRequest struct {
	Password     string `json:"password"`
	DisplayName  string `json:"display_name"`
	Role         string `json:"role"`
	WecomUserid  string `json:"wecom_userid"`
	FeishuOpenID string `json:"feishu_open_id"`
	Phone        string `json:"phone"`
	Email        string `json:"email"`
}

// teamResponse 是团队及其成员 ID 列表。升级步骤可以把 team 当作通知目标。
type teamResponse struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	MemberIDs []string `json:"member_ids"`
}

// teamRequest 是创建团队请求。
type teamRequest struct {
	Name      string   `json:"name"`
	MemberIDs []string `json:"member_ids"`
}

// teamUpdateRequest 是更新团队请求。MemberIDs 为 nil 表示不改成员；非 nil 则整表替换。
type teamUpdateRequest struct {
	Name      string    `json:"name"`
	MemberIDs *[]string `json:"member_ids"`
}

// userDetail 把用户行转成 API 响应，去掉密码哈希。
func userDetail(u sqlc.User) userDetailResponse {
	return userDetailResponse{
		ID:           formatUUID(u.ID),
		Username:     u.Username,
		Role:         u.Role,
		DisplayName:  u.DisplayName,
		WecomUserid:  textOrEmpty(u.WecomUserid),
		FeishuOpenID: textOrEmpty(u.FeishuOpenID),
		Phone:        textOrEmpty(u.Phone),
		Email:        textOrEmpty(u.Email),
	}
}

// validRole 只接受 admin 和 member。admin 才能改配置。
func validRole(role string) bool {
	return role == "admin" || role == "member"
}

// handleListUsers 分页列出用户。
func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	page := parsePage(r)
	total, err := s.queries.CountUsers(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	users, err := s.queries.ListUsers(r.Context(), sqlc.ListUsersParams{Limit: page.Limit, Offset: page.Offset})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	out := make([]userDetailResponse, 0, len(users))
	for _, u := range users {
		out = append(out, userDetail(u))
	}
	writeList(w, out, page, total)
}

// handleCreateUser 创建用户。用户名冲突返回 409。密码用 bcrypt 哈希后入库。
func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req createUserRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	// 校验必填字段和角色。
	if req.Username == "" || req.Password == "" || req.DisplayName == "" || !validRole(req.Role) {
		writeError(w, http.StatusBadRequest, "invalid_user")
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	user, err := s.queries.CreateUser(r.Context(), sqlc.CreateUserParams{
		Username:     req.Username,
		PasswordHash: hash,
		DisplayName:  req.DisplayName,
		Role:         req.Role,
		WecomUserid:  optionalText(req.WecomUserid),
		FeishuOpenID: optionalText(req.FeishuOpenID),
		Phone:        optionalText(req.Phone),
	})
	if err != nil {
		if isUniqueViolation(err) {
			writeError(w, http.StatusConflict, "conflict")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if email := strings.TrimSpace(req.Email); email != "" {
		if err := s.queries.UpdateUserEmail(r.Context(), sqlc.UpdateUserEmailParams{
			ID:    user.ID,
			Email: optionalText(email),
		}); err != nil {
			if isUniqueViolation(err) {
				writeError(w, http.StatusConflict, "conflict")
				return
			}
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		user.Email = optionalText(email)
	}
	writeJSON(w, http.StatusCreated, userDetail(user))
}

// handleGetUser 返回单个用户。
func (s *Server) handleGetUser(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	user, err := s.queries.GetUserByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, userDetail(user))
}

// handleUpdateUser 更新用户资料、角色、IM 绑定，可选改密码。不能把最后一个 admin 降级。
func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	existing, err := s.queries.GetUserByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	var req updateUserRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	displayName := req.DisplayName
	if displayName == "" {
		displayName = existing.DisplayName
	}
	role := req.Role
	if role == "" {
		role = existing.Role
	}
	if !validRole(role) {
		writeError(w, http.StatusBadRequest, "invalid_user")
		return
	}
	// 最后一个 admin 不能降成 member，否则系统无人能改配置，兜底通知也会失去对象。
	if existing.Role == "admin" && role != "admin" {
		admins, err := s.queries.CountAdmins(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		if admins <= 1 {
			writeError(w, http.StatusConflict, "conflict")
			return
		}
	}
	wecom := existing.WecomUserid
	if req.WecomUserid != "" {
		wecom = optionalText(req.WecomUserid)
	}
	feishu := existing.FeishuOpenID
	if req.FeishuOpenID != "" {
		feishu = optionalText(req.FeishuOpenID)
	}
	phone := existing.Phone
	if req.Phone != "" {
		phone = optionalText(req.Phone)
	}
	if email := strings.TrimSpace(req.Email); email != "" {
		if err := s.queries.UpdateUserEmail(r.Context(), sqlc.UpdateUserEmailParams{
			ID:    id,
			Email: optionalText(email),
		}); err != nil {
			if isUniqueViolation(err) {
				writeError(w, http.StatusConflict, "conflict")
				return
			}
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
	}
	user, err := s.queries.UpdateUser(r.Context(), sqlc.UpdateUserParams{
		ID:           id,
		DisplayName:  displayName,
		Role:         role,
		WecomUserid:  wecom,
		FeishuOpenID: feishu,
		Phone:        phone,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	// 管理员被降级后，修复内置 admin-only 策略，让兜底通知指向仍存在的 admin。
	if existing.Role == "admin" && role != "admin" {
		if err := s.repairBuiltinPolicyReferences(r.Context()); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
	}
	// 密码单独更新，避免把哈希逻辑混进资料更新语句。
	if req.Password != "" {
		hash, err := auth.HashPassword(req.Password)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		if err := s.queries.UpdateUserPassword(r.Context(), sqlc.UpdateUserPasswordParams{
			ID:           id,
			PasswordHash: hash,
		}); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
	}
	writeJSON(w, http.StatusOK, userDetail(user))
}

// handleDeleteUser 删除用户前检查：不能删掉最后一个 admin；若仍被升级步骤、排班或换班引用则拒绝。
// 删除管理员后会修复内置策略，保证兜底通知仍指向某个现存 admin。
func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	user, err := s.queries.GetUserByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	// 删除放进事务：修策略、清会话、清团队关系、删用户要么一起成功。
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	defer tx.Rollback(r.Context())
	q := s.queries.WithTx(tx)

	if user.Role == "admin" {
		admins, err := q.CountAdmins(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		if admins <= 1 {
			writeError(w, http.StatusConflict, "conflict")
			return
		}
	}
	// 先把内置策略从即将删除的用户上挪走，再检查业务引用。
	if err := s.repairBuiltinPolicyReferencesWith(r.Context(), q, id); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	refs, err := q.CountEscalationStepsByTarget(r.Context(), sqlc.CountEscalationStepsByTargetParams{
		TargetType: "user",
		TargetID:   id,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if refs > 0 {
		writeError(w, http.StatusConflict, "conflict")
		return
	}
	schedules, err := q.CountSchedulesByParticipant(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if schedules > 0 {
		writeError(w, http.StatusConflict, "conflict")
		return
	}
	overrides, err := q.CountScheduleOverridesByUser(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if overrides > 0 {
		writeError(w, http.StatusConflict, "conflict")
		return
	}
	// 先删会话和团队成员关系，再删用户，避免外键挡住删除。
	if err := q.DeleteUserSessions(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if err := q.DeleteUserTeamMemberships(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if err := q.DeleteUser(r.Context(), id); err != nil {
		if isForeignKeyViolation(err) {
			writeError(w, http.StatusConflict, "conflict")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// teamWithMembers 组装团队响应，附带成员 ID 列表。
func (s *Server) teamWithMembers(r *http.Request, team sqlc.Team) (teamResponse, error) {
	ids, err := s.queries.ListTeamMemberIDs(r.Context(), team.ID)
	if err != nil {
		return teamResponse{}, err
	}
	memberIDs := make([]string, 0, len(ids))
	for _, id := range ids {
		memberIDs = append(memberIDs, formatUUID(id))
	}
	return teamResponse{
		ID:        formatUUID(team.ID),
		Name:      team.Name,
		MemberIDs: memberIDs,
	}, nil
}

// replaceTeamMembers 先清空再写入成员。任一成员 ID 非法或不存在则返回 errInvalidMember。
func (s *Server) replaceTeamMembers(r *http.Request, q *sqlc.Queries, teamID pgtype.UUID, memberIDs []string) error {
	if err := q.DeleteTeamMembers(r.Context(), teamID); err != nil {
		return err
	}
	for _, raw := range memberIDs {
		userID, err := parseUUID(raw)
		if err != nil {
			return errInvalidMember
		}
		if _, err := q.GetUserByID(r.Context(), userID); err != nil {
			return errInvalidMember
		}
		if err := q.AddTeamMember(r.Context(), sqlc.AddTeamMemberParams{TeamID: teamID, UserID: userID}); err != nil {
			return err
		}
	}
	return nil
}

// errInvalidMember 表示团队成员 ID 非法或用户不存在。
var errInvalidMember = errors.New("invalid member")

// handleListTeams 分页列出团队及成员。
func (s *Server) handleListTeams(w http.ResponseWriter, r *http.Request) {
	page := parsePage(r)
	total, err := s.queries.CountTeams(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	teams, err := s.queries.ListTeams(r.Context(), sqlc.ListTeamsParams{Limit: page.Limit, Offset: page.Offset})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	out := make([]teamResponse, 0, len(teams))
	for _, team := range teams {
		item, err := s.teamWithMembers(r, team)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		out = append(out, item)
	}
	writeList(w, out, page, total)
}

// handleCreateTeam 创建团队并写入成员。名称冲突返回 409。
func (s *Server) handleCreateTeam(w http.ResponseWriter, r *http.Request) {
	var req teamRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "invalid_team")
		return
	}
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	defer tx.Rollback(r.Context())
	q := s.queries.WithTx(tx)
	team, err := q.CreateTeam(r.Context(), req.Name)
	if err != nil {
		if isUniqueViolation(err) {
			writeError(w, http.StatusConflict, "conflict")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if err := s.replaceTeamMembers(r, q, team.ID, req.MemberIDs); err != nil {
		if errors.Is(err, errInvalidMember) {
			writeError(w, http.StatusBadRequest, "invalid_member")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	resp, err := s.teamWithMembers(r, team)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}

// handleGetTeam 返回单个团队及成员。
func (s *Server) handleGetTeam(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	team, err := s.queries.GetTeam(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	resp, err := s.teamWithMembers(r, team)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleUpdateTeam 更新团队名称；若传入 member_ids 则整表替换成员。
func (s *Server) handleUpdateTeam(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	if _, err := s.queries.GetTeam(r.Context(), id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	var req teamUpdateRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "invalid_team")
		return
	}
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	defer tx.Rollback(r.Context())
	q := s.queries.WithTx(tx)
	team, err := q.UpdateTeam(r.Context(), sqlc.UpdateTeamParams{ID: id, Name: req.Name})
	if err != nil {
		if isUniqueViolation(err) {
			writeError(w, http.StatusConflict, "conflict")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if req.MemberIDs != nil {
		if err := s.replaceTeamMembers(r, q, team.ID, *req.MemberIDs); err != nil {
			if errors.Is(err, errInvalidMember) {
				writeError(w, http.StatusBadRequest, "invalid_member")
				return
			}
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	resp, err := s.teamWithMembers(r, team)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleDeleteTeam 删除团队。仍被升级步骤引用时返回 409。
func (s *Server) handleDeleteTeam(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	if _, err := s.queries.GetTeam(r.Context(), id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	refs, err := s.queries.CountEscalationStepsByTarget(r.Context(), sqlc.CountEscalationStepsByTargetParams{
		TargetType: "team",
		TargetID:   id,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if refs > 0 {
		writeError(w, http.StatusConflict, "conflict")
		return
	}
	// 被选成 OIDC 默认团队的组不能删，否则新成员登录后会落到空团队。
	oidcRefs, err := s.queries.CountOIDCDefaultTeamRefs(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if oidcRefs > 0 {
		writeError(w, http.StatusConflict, "conflict")
		return
	}
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	defer tx.Rollback(r.Context())
	q := s.queries.WithTx(tx)
	if err := q.DeleteTeamMembers(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if err := q.DeleteTeam(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
