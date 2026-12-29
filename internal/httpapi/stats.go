package httpapi

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/stats"
)

// handleStatsOverview 返回值班运营看板：告警数、故障数、MTTA、MTTR、降噪比例等。
func (s *Server) handleStatsOverview(w http.ResponseWriter, r *http.Request) {
	query, errCode := parseStatsQuery(r)
	if errCode != "" {
		writeError(w, http.StatusBadRequest, errCode)
		return
	}
	result, err := stats.Overview(r.Context(), s.db, query)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// parseStatsQuery 解析统计时间窗。默认最近 7 天；from 必须早于 to。
func parseStatsQuery(r *http.Request) (stats.Query, string) {
	now := time.Now().UTC()
	from := now.Add(-7 * 24 * time.Hour)
	to := now

	if raw := r.URL.Query().Get("from"); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return stats.Query{}, "invalid_time"
		}
		from = parsed.UTC()
	}
	if raw := r.URL.Query().Get("to"); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return stats.Query{}, "invalid_time"
		}
		to = parsed.UTC()
	}
	if !from.Before(to) {
		return stats.Query{}, "invalid_time"
	}

	var serviceID pgtype.UUID
	if raw := r.URL.Query().Get("service_id"); raw != "" {
		id, err := parseUUID(raw)
		if err != nil {
			return stats.Query{}, "invalid_service"
		}
		serviceID = id
	}

	return stats.Query{
		From:      pgtype.Timestamptz{Time: from, Valid: true},
		To:        pgtype.Timestamptz{Time: to, Valid: true},
		ServiceID: serviceID,
	}, ""
}
