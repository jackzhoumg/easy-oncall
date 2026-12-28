package httpapi

import (
	"errors"
	"io"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackzhoumg/easy-oncall/internal/notify"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

func (s *Server) handleWeComCallback(w http.ResponseWriter, r *http.Request) {
	s.handleIMCallback(w, r, "wecom_app", "wecom")
}

func (s *Server) handleFeishuCallback(w http.ResponseWriter, r *http.Request) {
	s.handleIMCallback(w, r, "feishu_app", "feishu")
}

func (s *Server) handleIMCallback(w http.ResponseWriter, r *http.Request, channelType, source string) {
	if s.sender == nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_callback")
		return
	}
	rows, err := s.queries.ListEnabledNotificationChannelsByType(r.Context(), channelType)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if len(rows) == 0 {
		writeError(w, http.StatusUnauthorized, "invalid_signature")
		return
	}
	var action notify.Action
	var parsed bool
	var lastErr error
	for _, row := range rows {
		channel, err := s.sender.OpenChannel(row)
		if err != nil {
			lastErr = err
			continue
		}
		req := r.Clone(r.Context())
		req.Body = io.NopCloser(bytesReader(body))
		got, err := channel.ParseCallback(req)
		if err != nil {
			lastErr = err
			continue
		}
		action = got
		parsed = true
		break
	}
	if !parsed {
		_ = lastErr
		writeError(w, http.StatusUnauthorized, "invalid_signature")
		return
	}
	if action.Echo != "" {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(action.Echo))
		return
	}
	if action.Challenge != "" {
		writeJSON(w, http.StatusOK, map[string]string{"challenge": action.Challenge})
		return
	}
	if action.IncidentID == "" || action.Type == "" {
		writeError(w, http.StatusBadRequest, "invalid_callback")
		return
	}

	user, err := s.lookupIMUser(r, source, action.IMUserID)
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "unbound", "message": "请先绑定 IM 账号"})
		return
	}
	if source == "wecom" && action.ResponseCode != "" {
		if incID, parseErr := parseUUID(action.IncidentID); parseErr == nil {
			_ = s.queries.SetWeComDeliveryResponseCode(r.Context(), sqlc.SetWeComDeliveryResponseCodeParams{
				ResponseCode: optionalText(action.ResponseCode),
				IncidentID:   incID,
				UserID:       user.ID,
			})
		}
	}

	version := action.Version
	if version <= 0 {
		id, parseErr := parseUUID(action.IncidentID)
		if parseErr != nil {
			writeError(w, http.StatusBadRequest, "invalid_id")
			return
		}
		inc, getErr := s.queries.GetIncident(r.Context(), id)
		if getErr != nil {
			if errors.Is(getErr, pgx.ErrNoRows) {
				writeError(w, http.StatusNotFound, "not_found")
				return
			}
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		version = int(inc.Version)
	}
	duration := action.DurationMinutes
	if action.Type == "snooze" && duration <= 0 {
		duration = 30
	}
	s.applyIncidentAction(w, r, action.IncidentID, action.Type, source, user, incidentActionRequest{
		Version:         version,
		DurationMinutes: duration,
	})
}

func (s *Server) lookupIMUser(r *http.Request, source, imUserID string) (sqlc.User, error) {
	if imUserID == "" {
		return sqlc.User{}, errors.New("missing im user")
	}
	switch source {
	case "wecom":
		return s.queries.GetUserByWecomUserID(r.Context(), optionalText(imUserID))
	case "feishu":
		return s.queries.GetUserByFeishuOpenID(r.Context(), optionalText(imUserID))
	default:
		return sqlc.User{}, errors.New("unknown source")
	}
}

func bytesReader(b []byte) *readCloser {
	return &readCloser{b: b}
}

type readCloser struct {
	b []byte
	i int
}

func (r *readCloser) Read(p []byte) (int, error) {
	if r.i >= len(r.b) {
		return 0, io.EOF
	}
	n := copy(p, r.b[r.i:])
	r.i += n
	return n, nil
}

func (r *readCloser) Close() error { return nil }
