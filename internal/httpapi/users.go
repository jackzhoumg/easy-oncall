package httpapi

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/auth"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

type userDetailResponse struct {
	ID           string `json:"id"`
	Username     string `json:"username"`
	Role         string `json:"role"`
	DisplayName  string `json:"display_name"`
	WecomUserid  string `json:"wecom_userid,omitempty"`
	FeishuOpenID string `json:"feishu_open_id,omitempty"`
	Phone        string `json:"phone,omitempty"`
}

type createUserRequest struct {
	Username     string `json:"username"`
	Password     string `json:"password"`
	DisplayName  string `json:"display_name"`
	Role         string `json:"role"`
	WecomUserid  string `json:"wecom_userid"`
	FeishuOpenID string `json:"feishu_open_id"`
	Phone        string `json:"phone"`
}

type updateUserRequest struct {
	Password     string `json:"password"`
	DisplayName  string `json:"display_name"`
	Role         string `json:"role"`
	WecomUserid  string `json:"wecom_userid"`
	FeishuOpenID string `json:"feishu_open_id"`
	Phone        string `json:"phone"`
}

type teamResponse struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	MemberIDs []string `json:"member_ids"`
}

type teamRequest struct {
	Name      string   `json:"name"`
	MemberIDs []string `json:"member_ids"`
}

type teamUpdateRequest struct {
	Name      string    `json:"name"`
	MemberIDs *[]string `json:"member_ids"`
}

func userDetail(u sqlc.User) userDetailResponse {
	return userDetailResponse{
		ID:           formatUUID(u.ID),
		Username:     u.Username,
		Role:         u.Role,
		DisplayName:  u.DisplayName,
		WecomUserid:  textOrEmpty(u.WecomUserid),
		FeishuOpenID: textOrEmpty(u.FeishuOpenID),
		Phone:        textOrEmpty(u.Phone),
	}
}

func validRole(role string) bool {
	return role == "admin" || role == "member"
}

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

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req createUserRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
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
	writeJSON(w, http.StatusCreated, userDetail(user))
}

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
	if existing.Role == "admin" && role != "admin" {
		if err := s.repairBuiltinPolicyReferences(r.Context()); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
	}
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

var errInvalidMember = errors.New("invalid member")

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
