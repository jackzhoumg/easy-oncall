package report

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/stats"
	"github.com/jackzhoumg/easy-oncall/internal/store"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

// shanghai 周报按值班同学的本地周一切周，避免 UTC 周日晚上把一周切断。
var shanghai = time.FixedZone("Asia/Shanghai", 8*3600)

// Weekly 是一周值班摘要。Payload 直接复用统计页的 Overview，避免两套口径。
type Weekly struct {
	ID        string       `json:"id"`
	WeekStart string       `json:"week_start"`
	WeekEnd   string       `json:"week_end"`
	CreatedAt string       `json:"created_at"`
	Stats     stats.Result `json:"stats"`
}

// PreviousWeek 返回 now 所在周的上一周：[周一 00:00, 下周一 00:00)，时区 Asia/Shanghai。
func PreviousWeek(now time.Time) (time.Time, time.Time) {
	local := now.In(shanghai)
	weekday := int(local.Weekday())
	if weekday == 0 {
		weekday = 7
	}
	thisMonday := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, shanghai).AddDate(0, 0, -(weekday - 1))
	start := thisMonday.AddDate(0, 0, -7)
	return start.UTC(), thisMonday.UTC()
}

// EnsurePrevious 若上一周周报还不存在，就按统计口径生成并落库。已存在则直接返回。
func EnsurePrevious(ctx context.Context, db *store.DB, now time.Time) (Weekly, error) {
	start, end := PreviousWeek(now)
	q := sqlc.New(db)
	row, err := q.GetWeeklyReportByStart(ctx, pgtype.Timestamptz{Time: start, Valid: true})
	if err == nil {
		return decodeWeekly(row)
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Weekly{}, err
	}
	return Generate(ctx, db, start, end)
}

// Generate 计算指定窗口的统计并写入 weekly_reports。同一 week_start 重复生成会覆盖旧结果。
func Generate(ctx context.Context, db *store.DB, start, end time.Time) (Weekly, error) {
	result, err := stats.Overview(ctx, db, stats.Query{
		From: pgtype.Timestamptz{Time: start, Valid: true},
		To:   pgtype.Timestamptz{Time: end, Valid: true},
	})
	if err != nil {
		return Weekly{}, err
	}
	payload, err := json.Marshal(result)
	if err != nil {
		return Weekly{}, err
	}
	row, err := sqlc.New(db).UpsertWeeklyReport(ctx, sqlc.UpsertWeeklyReportParams{
		WeekStart: pgtype.Timestamptz{Time: start, Valid: true},
		WeekEnd:   pgtype.Timestamptz{Time: end, Valid: true},
		Payload:   payload,
	})
	if err != nil {
		return Weekly{}, err
	}
	return decodeWeekly(row)
}

// MaybeGenerate 给 worker 周期调用。周一 09:00 之后如果上周周报还没有，就补生成。
func MaybeGenerate(ctx context.Context, db *store.DB, now time.Time) error {
	local := now.In(shanghai)
	if local.Weekday() == time.Monday && local.Hour() < 9 {
		return nil
	}
	_, err := EnsurePrevious(ctx, db, now)
	return err
}

// Decode 把库里的周报行转成 API 结构。
func Decode(row sqlc.WeeklyReport) (Weekly, error) {
	return decodeWeekly(row)
}

func decodeWeekly(row sqlc.WeeklyReport) (Weekly, error) {
	var result stats.Result
	if err := json.Unmarshal(row.Payload, &result); err != nil {
		return Weekly{}, err
	}
	if result.TopFingerprints == nil {
		result.TopFingerprints = []stats.FingerprintCount{}
	}
	if result.UserStats == nil {
		result.UserStats = []stats.UserStat{}
	}
	return Weekly{
		ID:        formatUUID(row.ID),
		WeekStart: row.WeekStart.Time.UTC().Format(time.RFC3339),
		WeekEnd:   row.WeekEnd.Time.UTC().Format(time.RFC3339),
		CreatedAt: row.CreatedAt.Time.UTC().Format(time.RFC3339),
		Stats:     result,
	}, nil
}

func formatUUID(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	b := id.Bytes
	return sprintfUUID(b)
}

func sprintfUUID(b [16]byte) string {
	const hexdigits = "0123456789abcdef"
	out := make([]byte, 36)
	j := 0
	for i := 0; i < 16; i++ {
		if i == 4 || i == 6 || i == 8 || i == 10 {
			out[j] = '-'
			j++
		}
		out[j] = hexdigits[b[i]>>4]
		out[j+1] = hexdigits[b[i]&0x0f]
		j += 2
	}
	return string(out)
}
