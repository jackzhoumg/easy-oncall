package httpapi

import (
	"net/http"
	"time"

	"github.com/jackzhoumg/easy-oncall/internal/report"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

// handleListWeeklyReports 列出已生成的周报。若上一周还没有，先补生成再返回。
func (s *Server) handleListWeeklyReports(w http.ResponseWriter, r *http.Request) {
	if _, err := report.EnsurePrevious(r.Context(), s.db, time.Now().UTC()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	page := parsePage(r)
	total, err := s.queries.CountWeeklyReports(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	rows, err := s.queries.ListWeeklyReports(r.Context(), sqlc.ListWeeklyReportsParams{Limit: page.Limit, Offset: page.Offset})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	out := make([]report.Weekly, 0, len(rows))
	for _, row := range rows {
		item, err := report.Decode(row)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		out = append(out, item)
	}
	writeList(w, out, page, total)
}
