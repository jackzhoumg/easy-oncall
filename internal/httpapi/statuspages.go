package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

type statusPageRequest struct {
	Name       string   `json:"name"`
	Public     bool     `json:"public"`
	MonitorIDs []string `json:"monitor_ids"`
}

type statusPageResponse struct {
	ID         string               `json:"id"`
	Name       string               `json:"name"`
	Slug       string               `json:"slug"`
	Public     bool                 `json:"public"`
	MonitorIDs []string             `json:"monitor_ids"`
	Monitors   []statusMonitorBrief `json:"monitors,omitempty"`
}

type statusMonitorBrief struct {
	Name          string          `json:"name"`
	Status        string          `json:"status"`
	Type          string          `json:"type,omitempty"`
	LastLatencyMS *int32          `json:"last_latency_ms,omitempty"`
	Uptime24h     *float64        `json:"uptime_24h,omitempty"`
	Heartbeat     []heartbeatBeat `json:"heartbeat"`
	Events        []statusEvent   `json:"events"`
}

type statusEvent struct {
	At     string `json:"at"`
	Status string `json:"status"`
}

func (s *Server) handleListStatusPages(w http.ResponseWriter, r *http.Request) {
	page := parsePage(r)
	total, err := s.queries.CountStatusPages(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	rows, err := s.queries.ListStatusPages(r.Context(), sqlc.ListStatusPagesParams{Limit: page.Limit, Offset: page.Offset})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	out := make([]statusPageResponse, 0, len(rows))
	for _, row := range rows {
		item, err := s.statusPageDetail(r, row, true)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		out = append(out, item)
	}
	writeList(w, out, page, total)
}

func (s *Server) handleCreateStatusPage(w http.ResponseWriter, r *http.Request) {
	var req statusPageRequest
	if err := decodeJSON(r, &req); err != nil || req.Name == "" {
		writeError(w, http.StatusBadRequest, "invalid_status_page")
		return
	}
	slug, err := randomSlug()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	page, err := s.queries.CreateStatusPage(r.Context(), sqlc.CreateStatusPageParams{Name: req.Name, Slug: slug, Public: req.Public})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if err := s.replaceStatusPageMonitors(r, page.ID, req.MonitorIDs); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_monitor")
		return
	}
	item, err := s.statusPageDetail(r, page, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleGetStatusPage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	page, err := s.queries.GetStatusPage(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	item, err := s.statusPageDetail(r, page, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleUpdateStatusPage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	var req statusPageRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	page, err := s.queries.UpdateStatusPage(r.Context(), sqlc.UpdateStatusPageParams{ID: id, Name: req.Name, Public: req.Public})
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if err := s.replaceStatusPageMonitors(r, page.ID, req.MonitorIDs); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_monitor")
		return
	}
	item, err := s.statusPageDetail(r, page, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleDeleteStatusPage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return
	}
	if err := s.queries.DeleteStatusPage(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePublicStatusPage(w http.ResponseWriter, r *http.Request) {
	page, err := s.queries.GetStatusPageBySlug(r.Context(), r.PathValue("slug"))
	if err != nil || !page.Public {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	item, err := s.statusPageDetail(r, page, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	item.ID = ""
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) statusPageDetail(r *http.Request, page sqlc.StatusPage, withMonitors bool) (statusPageResponse, error) {
	ids, err := s.queries.ListStatusPageMonitorIDs(r.Context(), page.ID)
	if err != nil {
		return statusPageResponse{}, err
	}
	out := statusPageResponse{
		ID: formatUUID(page.ID), Name: page.Name, Slug: page.Slug, Public: page.Public,
		MonitorIDs: make([]string, 0, len(ids)),
	}
	for _, id := range ids {
		out.MonitorIDs = append(out.MonitorIDs, formatUUID(id))
		if !withMonitors {
			continue
		}
		mon, err := s.queries.GetMonitor(r.Context(), id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			return statusPageResponse{}, err
		}
		detail, err := s.monitorDetail(r, mon)
		if err != nil {
			return statusPageResponse{}, err
		}
		out.Monitors = append(out.Monitors, statusMonitorBrief{
			Name:          mon.Name,
			Status:        mon.LastStatus,
			Type:          mon.Type,
			LastLatencyMS: detail.LastLatencyMS,
			Uptime24h:     detail.Uptime24h,
			Heartbeat:     detail.Heartbeat,
			Events:        s.statusEvents(r, mon.ID),
		})
	}
	return out, nil
}

func (s *Server) replaceStatusPageMonitors(r *http.Request, pageID pgtype.UUID, monitorIDs []string) error {
	if err := s.queries.ReplaceStatusPageMonitors(r.Context(), pageID); err != nil {
		return err
	}
	for _, raw := range monitorIDs {
		id, err := parseUUID(raw)
		if err != nil {
			return err
		}
		if err := s.queries.AddStatusPageMonitor(r.Context(), sqlc.AddStatusPageMonitorParams{StatusPageID: pageID, MonitorID: id}); err != nil {
			return err
		}
	}
	return nil
}

// statusEvents 从近 90 天检查结果里抽出状态翻转，给状态页时间线用。
func (s *Server) statusEvents(r *http.Request, monitorID pgtype.UUID) []statusEvent {
	rows, err := s.queries.ListMonitorResults(r.Context(), sqlc.ListMonitorResultsParams{MonitorID: monitorID, Limit: 2000, Offset: 0})
	if err != nil {
		return []statusEvent{}
	}
	cutoff := time.Now().UTC().Add(-90 * 24 * time.Hour)
	events := make([]statusEvent, 0)
	var prev *bool
	for i := len(rows) - 1; i >= 0; i-- {
		if !rows[i].CheckedAt.Valid || rows[i].CheckedAt.Time.Before(cutoff) {
			continue
		}
		ok := rows[i].Ok
		if prev != nil && *prev == ok {
			continue
		}
		status := "up"
		if !ok {
			status = "down"
		}
		events = append(events, statusEvent{At: rows[i].CheckedAt.Time.UTC().Format(time.RFC3339), Status: status})
		prev = &ok
	}
	return events
}

func randomSlug() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
