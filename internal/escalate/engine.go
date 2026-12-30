package escalate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/alert"
	"github.com/jackzhoumg/easy-oncall/internal/jobs"
	"github.com/jackzhoumg/easy-oncall/internal/schedule"
	"github.com/jackzhoumg/easy-oncall/internal/store"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

const (
	// 步骤未配置 wait_seconds 时，默认等 5 分钟再升到下一级。
	defaultWaitSeconds = 300
	// 认领后默认 30 分钟仍未关闭，就提醒认领人。
	defaultAckTimeoutSeconds = 1800
	// 提醒后再等 15 分钟仍未关闭，就通知策略最后一级。
	defaultAckEscalateSeconds = 900
	retryDelay                = 5 * time.Second
)

// defaultEngine 给包级 NotifyStep 用。测试和 API 进程都会 NewEngine，后创建的实例覆盖前者。
var defaultEngine *Engine

// Notifier 把“真正发 IM 消息”从升级引擎里拆出去。
// 引擎只决定何时通知谁；Sender 负责渠道细节。这是依赖倒置，方便测试时替换实现。
type Notifier interface {
	HandleNotify(ctx context.Context, payload json.RawMessage, attempts int) error
	RetryDelay(attempts int) time.Duration
	SyncIncident(ctx context.Context, incidentID string) error
}

// Engine 是升级引擎：故障触发后按策略逐级通知，超时未认领就升到下一级。
// 它本身不 sleep 等待，而是把未来要做的事写成 jobs，由 worker 到期领取。
type Engine struct {
	db       *store.DB
	queries  *sqlc.Queries
	queue    *jobs.Queue
	now      func() time.Time
	notifier Notifier
}

// SetNotifier 注入真正发 IM 的实现。API 进程和 worker 都会把 Sender 接进来。
func (e *Engine) SetNotifier(n Notifier) {
	e.notifier = n
}

// jobPayload 是各类任务共用的 JSON 载荷。不同 kind 只用其中一部分字段。
type jobPayload struct {
	IncidentID string `json:"incident_id"`
	AlertID    string `json:"alert_id"`
	SilenceID  string `json:"silence_id"`
	UserID     string `json:"user_id"`
	Step       int    `json:"step"`
	Loop       int    `json:"loop"`
	Cycle      int    `json:"cycle"`
	Reason     string `json:"reason"`
}

// NewEngine 创建升级引擎，并把实例登记为包级 defaultEngine，供 NotifyStep 包函数调用。
func NewEngine(db *store.DB) *Engine {
	e := &Engine{
		db:      db,
		queries: sqlc.New(db),
		queue:   jobs.New(db),
		now:     func() time.Time { return time.Now().UTC() },
	}
	defaultEngine = e
	return e
}

// NotifyStep 是包级入口，方便测试在不持有 Engine 指针时触发某一级通知。
func NotifyStep(ctx context.Context, incidentID string, step int) error {
	if defaultEngine == nil {
		return errors.New("escalate engine is not initialized")
	}
	return defaultEngine.NotifyStep(ctx, incidentID, step)
}

// NotifyStep 按当前周期和轮次，给指定升级步骤的目标人入队 notify 任务。
func (e *Engine) NotifyStep(ctx context.Context, incidentID string, step int) error {
	inc, policy, steps, err := e.loadIncidentPolicy(ctx, incidentID)
	if err != nil {
		return err
	}
	cycle, loop, err := e.currentCycleLoop(ctx, inc.ID, step)
	if err != nil {
		return err
	}
	return e.notifyStep(ctx, inc, policy, steps, step, loop, cycle, "escalate")
}

// Start 是 MaybeStart 的别名，保留给旧调用方。
func (e *Engine) Start(ctx context.Context, incidentID string) error {
	return e.MaybeStart(ctx, incidentID)
}

// MaybeStart 在故障处于 Triggered 且尚未为当前周期启动升级时，通知第 1 级并安排后续升级任务。
// needsStart 通过时间线事件判断，避免重复启动。
func (e *Engine) MaybeStart(ctx context.Context, incidentID string) error {
	// 加载故障、所属服务的升级策略和步骤，后续通知都依赖这三份数据。
	inc, policy, steps, err := e.loadIncidentPolicy(ctx, incidentID)
	if err != nil {
		return err
	}
	// 只有 Triggered 才走逐级升级；已认领、延时、关闭、静默都直接返回。
	if inc.Status != "Triggered" {
		return nil
	}
	needed, err := e.needsStart(ctx, inc.ID)
	if err != nil {
		return err
	}
	if !needed {
		return nil
	}
	if policy.NotifyDelaySeconds > 0 && inc.CreatedAt.Valid {
		readyAt := inc.CreatedAt.Time.Add(time.Duration(policy.NotifyDelaySeconds) * time.Second)
		if e.now().Before(readyAt) {
			return nil
		}
	}
	// cycle 是本轮升级的代数：unack / 延时到期后会开新周期，旧 escalate 任务靠它对齐后丢弃。
	cycle, err := e.nextCycle(ctx, inc.ID)
	if err != nil {
		return err
	}
	if err := e.notifyStep(ctx, inc, policy, steps, 1, 0, cycle, "triggered"); err != nil {
		return err
	}
	if err := e.scheduleAfterStep(ctx, inc, policy, steps, 1, 0, cycle); err != nil {
		return err
	}
	return e.writeEvent(ctx, inc.ID, "escalation_started", map[string]any{"cycle": cycle})
}

// MaybeStartOpen 是 worker 每秒的兜底扫描：给漏启动的 Triggered 故障补升级，并给已认领故障补 ack 超时任务。
func (e *Engine) MaybeStartOpen(ctx context.Context) error {
	// 兜底扫描：进程重启或入队失败后，Triggered 故障可能没启动升级。
	rows, err := e.db.Query(ctx, `select id from incidents where status = 'Triggered'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id pgtype.UUID
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, formatUUID(id))
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if err := e.MaybeStart(ctx, id); err != nil {
			return err
		}
	}
	return e.maybeEnqueueMissingAckTimeouts(ctx)
}

// maybeEnqueueMissingAckTimeouts 找出已认领故障，补上丢失的 ack_timeout 任务。
func (e *Engine) maybeEnqueueMissingAckTimeouts(ctx context.Context) error {
	rows, err := e.db.Query(ctx, `select id from incidents where status = 'Acknowledged'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id pgtype.UUID
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, formatUUID(id))
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if err := e.ensureAckTimeout(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// ensureAckTimeout 若故障仍是 Acknowledged，且队列里没有 ack 超时任务、本周期也还没提醒过，就重新 OnAck。
func (e *Engine) ensureAckTimeout(ctx context.Context, incidentID string) error {
	inc, _, _, err := e.loadIncidentPolicy(ctx, incidentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if inc.Status != "Acknowledged" {
		return nil
	}
	cycle, err := e.currentCycle(ctx, inc.ID)
	if err != nil {
		return err
	}
	var pending int
	if err := e.db.QueryRow(ctx, `
		select count(*) from jobs
		where kind in ('ack_timeout', 'ack_escalate')
		  and payload->>'incident_id' = $1
	`, incidentID).Scan(&pending); err != nil {
		return err
	}
	if pending > 0 {
		return nil
	}
	already, err := e.alreadyNotified(ctx, inc.ID, 0, 0, cycle, "ack_timeout")
	if err != nil {
		return err
	}
	if already {
		return nil
	}
	return e.OnAck(ctx, incidentID)
}

// OnAck 在认领成功后安排 ack_timeout 任务。
// 若认领后长时间未关闭，会先提醒认领人，再升级到策略最后一级。
func (e *Engine) OnAck(ctx context.Context, incidentID string) error {
	inc, policy, _, err := e.loadIncidentPolicy(ctx, incidentID)
	if err != nil {
		return err
	}
	if inc.Status != "Acknowledged" {
		return nil
	}
	timeout := policy.AckTimeoutSeconds
	if timeout <= 0 {
		timeout = defaultAckTimeoutSeconds
	}
	cycle, err := e.currentCycle(ctx, inc.ID)
	if err != nil {
		return err
	}
	// 优先从认领时刻起算超时；若已经过期，立刻排队，避免补任务时再空等一轮。
	runAt := e.now().Add(time.Duration(timeout) * time.Second)
	if inc.AcknowledgedAt.Valid {
		runAt = inc.AcknowledgedAt.Time.UTC().Add(time.Duration(timeout) * time.Second)
		if !runAt.After(e.now()) {
			runAt = e.now()
		}
	}
	// unique key 带故障和周期，同一轮认领只会排一次 ack_timeout（幂等）。
	return e.queue.Enqueue(ctx, "ack_timeout", fmt.Sprintf("ack_timeout:%s:c%d", incidentID, cycle), map[string]any{
		"incident_id": incidentID,
		"cycle":       cycle,
	}, runAt)
}

// Drain 把队列抽干：反复 DrainOnce，直到没有到期任务，再做一次 MaybeStartOpen 兜底。
func (e *Engine) Drain(ctx context.Context) error {
	for {
		n, err := e.DrainOnce(ctx, 20)
		if err != nil {
			return err
		}
		if n == 0 {
			return e.MaybeStartOpen(ctx)
		}
	}
}

// DrainOnce 领取一批到期任务并逐条处理。
// 失败则按延迟重试；notify 任务的重试间隔由 Notifier 决定（指数退避）。
func (e *Engine) DrainOnce(ctx context.Context, limit int) (int, error) {
	// ClaimDue 用 SKIP LOCKED 领取到期任务，多 worker 不会抢同一行。
	claimed, err := e.queue.ClaimDue(ctx, limit)
	if err != nil {
		return 0, err
	}
	for i, job := range claimed {
		if err := e.HandleJob(ctx, job); err != nil {
			delay := retryDelay
			if job.Kind == "notify" && e.notifier != nil {
				delay = e.notifier.RetryDelay(job.Attempts)
			}
			if err := e.queue.Fail(ctx, job.ID, err.Error(), e.now().Add(delay)); err != nil {
				_ = e.queue.Unlock(ctx, job.ID)
			}
			continue
		}
		if err := e.queue.Complete(ctx, job.ID); err != nil {
			// Complete 失败时，把本批尚未处理完的任务解锁，避免它们一直停在 locked_at。
			e.unlockClaimed(ctx, claimed[i:])
			return len(claimed), err
		}
	}
	return len(claimed), nil
}

// syncIncident 在故障状态变化后，尽力更新已发出的 IM 卡片。失败忽略，不回滚业务操作。
func (e *Engine) syncIncident(ctx context.Context, incidentID string) {
	if e.notifier == nil || incidentID == "" {
		return
	}
	_ = e.notifier.SyncIncident(ctx, incidentID)
}

// CancelSuppressedNotifyWork 在故障被静默后，删掉尚未执行的 notify / escalate 任务，避免继续打扰。
func (e *Engine) CancelSuppressedNotifyWork(ctx context.Context, incidentID string) error {
	return e.cancelSuppressedNotifyWork(ctx, incidentID)
}

// cancelSuppressedNotifyWork 仅在故障仍是 Suppressed 时，删除尚未锁定的 notify / escalate 任务。
func (e *Engine) cancelSuppressedNotifyWork(ctx context.Context, incidentID string) error {
	if incidentID == "" {
		return nil
	}
	inc, err := e.getIncident(ctx, incidentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if inc.Status != "Suppressed" {
		return nil
	}
	_, err = e.db.Exec(ctx, `
		delete from jobs
		where payload->>'incident_id' = $1
		  and locked_at is null
		  and kind in ('notify', 'escalate')
	`, incidentID)
	return err
}

// incidentStatusForAlert 在处理告警前记下关联故障的 ID 和状态，处理后用来判断是否需要同步 IM 卡片。
func (e *Engine) incidentStatusForAlert(ctx context.Context, alertID string) (string, string) {
	id, err := parseUUID(alertID)
	if err != nil {
		return "", ""
	}
	alertRow, err := e.queries.GetAlert(ctx, id)
	if err != nil {
		return "", ""
	}
	if existing, err := e.queries.GetIncidentIDByAlertID(ctx, alertRow.ID); err == nil {
		inc, getErr := e.queries.GetIncident(ctx, existing)
		if getErr != nil {
			return formatUUID(existing), ""
		}
		return formatUUID(inc.ID), inc.Status
	}
	inc, err := e.queries.GetLatestIncidentByFingerprint(ctx, sqlc.GetLatestIncidentByFingerprintParams{
		ServiceID:   alertRow.ServiceID,
		Fingerprint: alertRow.Fingerprint,
	})
	if err != nil {
		inc, err = e.queries.GetOpenIncidentByFingerprint(ctx, sqlc.GetOpenIncidentByFingerprintParams{
			ServiceID:   alertRow.ServiceID,
			Fingerprint: alertRow.Fingerprint,
		})
		if err != nil {
			return "", ""
		}
	}
	return formatUUID(inc.ID), inc.Status
}

// syncIfStatusChanged 仅在故障 ID 或状态相对处理前发生变化时同步卡片。
func (e *Engine) syncIfStatusChanged(ctx context.Context, incidentID, prevID, prevStatus string) {
	if incidentID == "" {
		return
	}
	inc, err := e.getIncident(ctx, incidentID)
	if err != nil {
		return
	}
	if prevStatus == "" {
		return
	}
	if prevID != "" && prevID != incidentID {
		e.syncIncident(ctx, incidentID)
		return
	}
	if prevStatus != inc.Status {
		e.syncIncident(ctx, incidentID)
	}
}

// suppressedIncidentIDs 拍一张当前被静默故障的快照，供 lift_silence 之后对比哪些故障被解除。
func (e *Engine) suppressedIncidentIDs(ctx context.Context) map[string]struct{} {
	out := map[string]struct{}{}
	rows, err := e.queries.ListSuppressedIncidents(ctx)
	if err != nil {
		return out
	}
	for _, inc := range rows {
		out[formatUUID(inc.ID)] = struct{}{}
	}
	return out
}

// syncLiftedIncidents 对解除静默的故障同步 IM 卡片，让群和私聊看到最新状态。
func (e *Engine) syncLiftedIncidents(ctx context.Context, before map[string]struct{}) {
	for id := range before {
		inc, err := e.getIncident(ctx, id)
		if err != nil {
			continue
		}
		if inc.Status != "Suppressed" {
			e.syncIncident(ctx, id)
		}
	}
}

// unlockClaimed 在 Complete 失败时释放本批剩余锁，让任务能被再次领取。
func (e *Engine) unlockClaimed(ctx context.Context, claimed []jobs.Job) {
	for _, job := range claimed {
		_ = e.queue.Unlock(ctx, job.ID)
	}
}

// HandleJob 按任务类型分发。这是 worker 的命令分发器：
// process_alert 收敛告警，escalate 走下一级，notify 真正发消息，lift_silence / snooze 处理到期。
func (e *Engine) HandleJob(ctx context.Context, job jobs.Job) error {
	var payload jobPayload
	if len(job.Payload) > 0 {
		if err := json.Unmarshal(job.Payload, &payload); err != nil {
			return err
		}
	}
	// 按 kind 分发。未知类型返回错误，让队列走 Fail 重试，而不是静默丢掉。
	switch job.Kind {
	case "process_alert":
		if payload.AlertID == "" {
			return errors.New("process_alert missing alert_id")
		}
		// 先记下旧状态，收敛后再决定要不要刷新 IM 卡片。
		prevID, prevStatus := e.incidentStatusForAlert(ctx, payload.AlertID)
		incidentID, err := alert.Process(ctx, e.db, payload.AlertID)
		if err != nil {
			return err
		}
		if incidentID == "" {
			return nil
		}
		e.syncIfStatusChanged(ctx, incidentID, prevID, prevStatus)
		if err := e.cancelSuppressedNotifyWork(ctx, incidentID); err != nil {
			return err
		}
		return e.MaybeStart(ctx, incidentID)
	case "lift_silence":
		before := e.suppressedIncidentIDs(ctx)
		if err := alert.LiftExpiredSuppressions(ctx, e.db); err != nil {
			return err
		}
		e.syncLiftedIncidents(ctx, before)
		if err := e.MaybeStartOpen(ctx); err != nil {
			return err
		}
		return e.keepLiftSilenceIfNotDue(ctx, job, payload)
	case "escalate":
		return e.handleEscalate(ctx, payload)
	case "snooze":
		if err := e.handleSnooze(ctx, job, payload); err != nil {
			return err
		}
		e.syncIncident(ctx, payload.IncidentID)
		return nil
	case "ack_timeout":
		return e.handleAckTimeout(ctx, payload)
	case "ack_escalate":
		return e.handleAckEscalate(ctx, payload)
	case "notify":
		if e.notifier == nil {
			return nil
		}
		return e.notifier.HandleNotify(ctx, job.Payload, job.Attempts)
	default:
		return fmt.Errorf("unknown job kind %s", job.Kind)
	}
}

// handleEscalate 执行某一级升级。
// 故障已不是 Triggered、周期号对不上、或周期已被 unack/snooze_expired 作废时，直接丢弃过期任务。
func (e *Engine) handleEscalate(ctx context.Context, payload jobPayload) error {
	inc, policy, steps, err := e.loadIncidentPolicy(ctx, payload.IncidentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	// 状态、周期、作废标记任一不对，都说明这是过期任务，直接丢弃。
	if inc.Status != "Triggered" {
		return nil
	}
	cycle, err := e.currentCycle(ctx, inc.ID)
	if err != nil {
		return err
	}
	if payload.Cycle != cycle {
		return nil
	}
	stale, err := e.cycleInvalidated(ctx, inc.ID)
	if err != nil {
		return err
	}
	if stale {
		return nil
	}
	step := payload.Step
	if step <= 0 {
		step = 1
	}
	if err := e.notifyStep(ctx, inc, policy, steps, step, payload.Loop, payload.Cycle, "escalate"); err != nil {
		return err
	}
	return e.scheduleAfterStep(ctx, inc, policy, steps, step, payload.Loop, payload.Cycle)
}

// handleSnooze 处理延时到期：先把 Snoozed 拉回 Triggered，再通知相关人并重新启动升级。
func (e *Engine) handleSnooze(ctx context.Context, job jobs.Job, payload jobPayload) error {
	inc, err := e.getIncident(ctx, payload.IncidentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if inc.Status != "Snoozed" && inc.Status != "Triggered" {
		return nil
	}
	if inc.Status == "Snoozed" {
		// 延时窗口还没到，把任务改到 snoozed_until 再执行。
		if !snoozeDue(inc, e.now()) {
			return e.rescheduleSnoozeJob(ctx, job, inc)
		}
		updated, err := e.expireSnooze(ctx, inc.ID)
		if err != nil {
			return err
		}
		inc, err = e.getIncident(ctx, payload.IncidentID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			return err
		}
		if inc.Status == "Snoozed" {
			return e.rescheduleSnoozeJob(ctx, job, inc)
		}
		if !updated && inc.Status != "Triggered" {
			return nil
		}
		if inc.Status != "Triggered" {
			return nil
		}
	}
	expired, err := e.hasEvent(ctx, inc.ID, "snooze_expired")
	if err != nil {
		return err
	}
	if !expired {
		if err := e.writeEvent(ctx, inc.ID, "snooze_expired", map[string]any{}); err != nil {
			return err
		}
	}
	already, err := e.snoozeExpiryAlreadyNotified(ctx, inc.ID)
	if err != nil {
		return err
	}
	if already {
		return e.MaybeStart(ctx, payload.IncidentID)
	}
	_, _, steps, err := e.loadIncidentPolicy(ctx, payload.IncidentID)
	if err != nil {
		return err
	}
	users, err := e.snoozeExpiryUsers(ctx, inc, steps)
	if err != nil {
		return err
	}
	cycle, err := e.currentCycle(ctx, inc.ID)
	if err != nil {
		return err
	}
	if err := e.notifyUsers(ctx, inc, users, 0, 0, cycle, "snooze_expired"); err != nil {
		return err
	}
	return e.MaybeStart(ctx, payload.IncidentID)
}

// snoozeDue 判断延时窗口是否已经结束。
func snoozeDue(inc sqlc.Incident, now time.Time) bool {
	return inc.SnoozedUntil.Valid && !inc.SnoozedUntil.Time.After(now)
}

// rescheduleSnoozeJob 延时尚未到期时，把 snooze 任务改到 snoozed_until。
func (e *Engine) rescheduleSnoozeJob(ctx context.Context, job jobs.Job, inc sqlc.Incident) error {
	if job.ID == "" {
		return nil
	}
	runAt := e.now().Add(retryDelay)
	if inc.SnoozedUntil.Valid {
		runAt = inc.SnoozedUntil.Time.UTC()
	}
	return e.queue.Reschedule(ctx, job.ID, runAt)
}

// keepLiftSilenceIfNotDue 静默结束时间被改晚后，把 lift_silence 任务改到新的 ends_at。
func (e *Engine) keepLiftSilenceIfNotDue(ctx context.Context, job jobs.Job, payload jobPayload) error {
	if payload.SilenceID == "" {
		return nil
	}
	id, err := parseUUID(payload.SilenceID)
	if err != nil {
		return nil
	}
	silence, err := e.queries.GetSilence(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if silence.EndsAt.Valid && silence.EndsAt.Time.After(e.now()) {
		if job.ID == "" {
			return nil
		}
		return e.queue.Reschedule(ctx, job.ID, silence.EndsAt.Time.UTC())
	}
	return nil
}

// expireSnooze 用条件更新把到期的 Snoozed 拉回 Triggered。
// WHERE 同时检查状态和 snoozed_until，并发时只有一个 worker 能改成功。
func (e *Engine) expireSnooze(ctx context.Context, incidentID pgtype.UUID) (bool, error) {
	tx, err := e.db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)

	// 状态机流转：Snoozed → Triggered，并 bump version，让旧卡片上的乐观锁失效。
	tag, err := tx.Exec(ctx, `
		update incidents
		set status = 'Triggered',
		    snoozed_until = null,
		    updated_at = $2,
		    version = version + 1
		where id = $1 and status = 'Snoozed'
		  and snoozed_until is not null
		  and snoozed_until <= $2
	`, incidentID, e.now())
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}
	raw, err := json.Marshal(map[string]any{})
	if err != nil {
		return false, err
	}
	if _, err := e.queries.WithTx(tx).CreateIncidentEvent(ctx, sqlc.CreateIncidentEventParams{
		IncidentID: incidentID,
		Source:     "system",
		Action:     "snooze_expired",
		Detail:     raw,
	}); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// handleAckTimeout 认领超时后提醒当前认领人，并再排一条 ack_escalate。
func (e *Engine) handleAckTimeout(ctx context.Context, payload jobPayload) error {
	inc, policy, _, err := e.loadIncidentPolicy(ctx, payload.IncidentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if inc.Status != "Acknowledged" {
		return nil
	}
	cycle, err := e.currentCycle(ctx, inc.ID)
	if err != nil {
		return err
	}
	if payload.Cycle != cycle {
		return nil
	}
	var users []string
	if inc.AssigneeID.Valid {
		users = []string{formatUUID(inc.AssigneeID)}
	}
	if err := e.notifyUsers(ctx, inc, users, 0, 0, payload.Cycle, "ack_timeout"); err != nil {
		return err
	}
	wait := policy.AckEscalateSeconds
	if wait <= 0 {
		wait = defaultAckEscalateSeconds
	}
	return e.queue.Enqueue(ctx, "ack_escalate", fmt.Sprintf("ack_escalate:%s:c%d", payload.IncidentID, payload.Cycle), map[string]any{
		"incident_id": payload.IncidentID,
		"cycle":       payload.Cycle,
	}, e.now().Add(time.Duration(wait)*time.Second))
}

// handleAckEscalate 认领超时提醒后仍未关闭时，通知升级策略的最后一级。
func (e *Engine) handleAckEscalate(ctx context.Context, payload jobPayload) error {
	inc, policy, steps, err := e.loadIncidentPolicy(ctx, payload.IncidentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if inc.Status != "Acknowledged" {
		return nil
	}
	cycle, err := e.currentCycle(ctx, inc.ID)
	if err != nil {
		return err
	}
	if payload.Cycle != cycle {
		return nil
	}
	last := lastStepOrder(steps)
	return e.notifyStep(ctx, inc, policy, steps, last, 0, payload.Cycle, "ack_escalate")
}

// scheduleAfterStep 在通知完当前级后，按 wait_seconds 入队下一级 escalate；没有下一步则记 escalation_exhausted。
func (e *Engine) scheduleAfterStep(ctx context.Context, inc sqlc.Incident, policy sqlc.EscalationPolicy, steps []sqlc.EscalationStep, step, loop, cycle int) error {
	if inc.Status != "Triggered" {
		return nil
	}
	wait := waitForStep(steps, step)
	nextStep, nextLoop, ok := nextEscalation(steps, policy, step, loop)
	if !ok {
		already, err := e.hasEvent(ctx, inc.ID, "escalation_exhausted")
		if err != nil {
			return err
		}
		if already {
			return nil
		}
		return e.writeEvent(ctx, inc.ID, "escalation_exhausted", map[string]any{
			"step":  step,
			"loop":  loop,
			"cycle": cycle,
		})
	}
	incidentID := formatUUID(inc.ID)
	return e.queue.Enqueue(ctx, "escalate", fmt.Sprintf("escalate:%s:c%d:l%d:s%d", incidentID, cycle, nextLoop, nextStep), map[string]any{
		"incident_id": incidentID,
		"step":        nextStep,
		"loop":        nextLoop,
		"cycle":       cycle,
	}, e.now().Add(time.Duration(wait)*time.Second))
}

// nextEscalation 计算下一步。未到最后一级则 step+1；
// 若策略允许 LoopLastLevel 且尚未循环过，则回到第一级再走一轮；否则升级耗尽。
func nextEscalation(steps []sqlc.EscalationStep, policy sqlc.EscalationPolicy, step, loop int) (int, int, bool) {
	last := lastStepOrder(steps)
	if step < last {
		return step + 1, loop, true
	}
	if loop == 0 && policy.LoopLastLevel {
		return firstStepOrder(steps), 1, true
	}
	return 0, 0, false
}

// notifyStep 解析某一级的目标用户，再交给 notifyUsers 入队。
func (e *Engine) notifyStep(ctx context.Context, inc sqlc.Incident, policy sqlc.EscalationPolicy, steps []sqlc.EscalationStep, step, loop, cycle int, reason string) error {
	users, err := e.resolveStepUsers(ctx, steps, step)
	if err != nil {
		return err
	}
	return e.notifyUsers(ctx, inc, users, step, loop, cycle, reason)
}

// notifyUsers 为每个目标用户入队一条 notify 任务。
// unique key 包含故障、周期、轮次、步骤、原因和用户，重复调度不会重复通知（幂等）。
// 解析不到任何人时走 fallback：记录 no_notify_target，并改为通知管理员。
func (e *Engine) notifyUsers(ctx context.Context, inc sqlc.Incident, users []string, step, loop, cycle int, reason string) error {
	unique := dedup(users)
	incidentID := formatUUID(inc.ID)
	// fallback：策略解析不到任何人时，改通知管理员，并在时间线留下 no_notify_target。
	if len(unique) == 0 {
		alreadyMissing, err := e.hasEvent(ctx, inc.ID, "no_notify_target")
		if err != nil {
			return err
		}
		if !alreadyMissing {
			if err := e.writeEvent(ctx, inc.ID, "no_notify_target", map[string]any{
				"step":   step,
				"loop":   loop,
				"cycle":  cycle,
				"reason": reason,
			}); err != nil {
				return err
			}
		}
		admins, err := e.adminNotifyUsers(ctx, inc)
		if err != nil {
			return err
		}
		unique = admins
		reason = "no_notify_target"
	}
	// 入队 notify：真正发 IM 由 worker 领取后交给 Notifier，引擎这里只决定“通知谁”。
	for _, userID := range unique {
		key := fmt.Sprintf("notify:%s:c%d:l%d:s%d:%s:%s", incidentID, cycle, loop, step, reason, userID)
		if err := e.queue.Enqueue(ctx, "notify", key, map[string]any{
			"incident_id": incidentID,
			"user_id":     userID,
			"step":        step,
			"loop":        loop,
			"cycle":       cycle,
			"reason":      reason,
		}, e.now()); err != nil {
			return err
		}
	}
	already, err := e.alreadyNotified(ctx, inc.ID, step, loop, cycle, reason)
	if err != nil {
		return err
	}
	if already {
		return nil
	}
	return e.writeEvent(ctx, inc.ID, "notified", map[string]any{
		"step":     step,
		"loop":     loop,
		"cycle":    cycle,
		"reason":   reason,
		"user_ids": unique,
	})
}

// adminNotifyUsers 在找不到值班人时，选出管理员作为 fallback 通知对象。
// 服务策略和内置策略都没有配置任何通知渠道时，返回空，避免无意义地打扰管理员。
func (e *Engine) adminNotifyUsers(ctx context.Context, inc sqlc.Incident) ([]string, error) {
	policy, err := ResolveIncidentPolicy(ctx, e.queries, inc, e.now())
	if err != nil {
		return nil, err
	}
	if !policy.AppChannelID.Valid && !policy.GroupChannelID.Valid {
		builtin, berr := e.queries.GetBuiltinEscalationPolicy(ctx)
		if berr != nil {
			if errors.Is(berr, pgx.ErrNoRows) {
				return nil, nil
			}
			return nil, berr
		}
		if !builtin.AppChannelID.Valid && !builtin.GroupChannelID.Valid {
			return nil, nil
		}
	}
	ids, err := e.queries.ListAdminIDs(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, formatUUID(id))
	}
	return out, nil
}

// resolveStepUsers 收集某一步上所有目标（可能有多条同 step_order 的配置）并去重。
func (e *Engine) resolveStepUsers(ctx context.Context, steps []sqlc.EscalationStep, step int) ([]string, error) {
	var users []string
	for _, item := range steps {
		if int(item.StepOrder) != step {
			continue
		}
		resolved, err := e.resolveTarget(ctx, item.TargetType, item.TargetID)
		if err != nil {
			return nil, err
		}
		users = append(users, resolved...)
	}
	return dedup(users), nil
}

// resolveTarget 把升级步骤的目标解析成用户 ID 列表。
// user 直接返回；team 展开成员；schedule 计算当前值班人。排班算不出来时返回空，而不是让整个升级失败。
func (e *Engine) resolveTarget(ctx context.Context, targetType string, targetID pgtype.UUID) ([]string, error) {
	switch targetType {
	case "user":
		if _, err := e.queries.GetUserByID(ctx, targetID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, nil
			}
			return nil, err
		}
		return []string{formatUUID(targetID)}, nil
	case "team":
		ids, err := e.queries.ListTeamMemberIDs(ctx, targetID)
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, len(ids))
		for _, id := range ids {
			out = append(out, formatUUID(id))
		}
		return out, nil
	case "schedule":
		row, err := e.queries.GetSchedule(ctx, targetID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, nil
			}
			return nil, err
		}
		overrides, err := e.queries.ListScheduleOverrides(ctx, row.ID)
		if err != nil {
			return nil, err
		}
		layers, err := e.queries.ListScheduleLayers(ctx, row.ID)
		if err != nil {
			return nil, err
		}
		userID, err := schedule.OnCallLayered(toRotateSchedule(row), int(row.WeekdayMask), toScheduleLayers(layers), toRotateOverrides(overrides), e.now())
		if err != nil {
			return nil, nil
		}
		return []string{userID}, nil
	default:
		return nil, nil
	}
}

// loadIncidentPolicy 一次取出故障、所属服务绑定的升级策略，以及策略步骤。
func (e *Engine) loadIncidentPolicy(ctx context.Context, incidentID string) (sqlc.Incident, sqlc.EscalationPolicy, []sqlc.EscalationStep, error) {
	inc, err := e.getIncident(ctx, incidentID)
	if err != nil {
		return sqlc.Incident{}, sqlc.EscalationPolicy{}, nil, err
	}
	policy, err := ResolveIncidentPolicy(ctx, e.queries, inc, e.now())
	if err != nil {
		return sqlc.Incident{}, sqlc.EscalationPolicy{}, nil, err
	}
	steps, err := e.queries.ListEscalationSteps(ctx, policy.ID)
	if err != nil {
		return sqlc.Incident{}, sqlc.EscalationPolicy{}, nil, err
	}
	return inc, policy, steps, nil
}

// getIncident 把字符串 ID 解析成 UUID 后查故障。
func (e *Engine) getIncident(ctx context.Context, incidentID string) (sqlc.Incident, error) {
	id, err := parseUUID(incidentID)
	if err != nil {
		return sqlc.Incident{}, err
	}
	return e.queries.GetIncident(ctx, id)
}

// snoozeExpiryUsers 延时到期时通知当前认领人，以及策略里所有排班的当前值班人。
func (e *Engine) snoozeExpiryUsers(ctx context.Context, inc sqlc.Incident, steps []sqlc.EscalationStep) ([]string, error) {
	var users []string
	if inc.AssigneeID.Valid {
		users = append(users, formatUUID(inc.AssigneeID))
	}
	for _, step := range steps {
		if step.TargetType != "schedule" {
			continue
		}
		resolved, err := e.resolveTarget(ctx, step.TargetType, step.TargetID)
		if err != nil {
			return nil, err
		}
		users = append(users, resolved...)
	}
	return dedup(users), nil
}

// cycleInvalidated 若最近一次 unack / snooze_expired 不早于最近一次 escalation_started，说明当前周期已被作废。
func (e *Engine) cycleInvalidated(ctx context.Context, incidentID pgtype.UUID) (bool, error) {
	var lastStart, lastInvalid pgtype.Timestamptz
	err := e.db.QueryRow(ctx, `
		select
		  (select created_at from incident_events
		    where incident_id = $1 and action = 'escalation_started'
		    order by created_at desc, id desc limit 1),
		  (select created_at from incident_events
		    where incident_id = $1 and action in ('unack', 'snooze_expired')
		    order by created_at desc, id desc limit 1)
	`, incidentID).Scan(&lastStart, &lastInvalid)
	if err != nil {
		return false, err
	}
	if !lastInvalid.Valid {
		return false, nil
	}
	if !lastStart.Valid {
		return true, nil
	}
	return !lastInvalid.Time.Before(lastStart.Time), nil
}

// snoozeExpiryAlreadyNotified 判断最近一次延时到期后是否已经发过 snooze_expired 通知，避免重复打扰。
func (e *Engine) snoozeExpiryAlreadyNotified(ctx context.Context, incidentID pgtype.UUID) (bool, error) {
	var lastExpired, lastNotified pgtype.Timestamptz
	err := e.db.QueryRow(ctx, `
		select
		  (select created_at from incident_events
		    where incident_id = $1 and action = 'snooze_expired'
		    order by created_at desc, id desc limit 1),
		  (select created_at from incident_events
		    where incident_id = $1 and action = 'notified'
		      and coalesce(detail->>'reason', '') = 'snooze_expired'
		    order by created_at desc, id desc limit 1)
	`, incidentID).Scan(&lastExpired, &lastNotified)
	if err != nil {
		return false, err
	}
	if !lastExpired.Valid || !lastNotified.Valid {
		return false, nil
	}
	return !lastNotified.Time.Before(lastExpired.Time), nil
}

// hasEvent 检查时间线上是否出现过某个 action，用于幂等写事件。
func (e *Engine) hasEvent(ctx context.Context, incidentID pgtype.UUID, action string) (bool, error) {
	var n int
	err := e.db.QueryRow(ctx, `
		select count(*) from incident_events
		where incident_id = $1 and action = $2
	`, incidentID, action).Scan(&n)
	return n > 0, err
}

// needsStart 比较最近一次“需要启动升级”的事件和最近一次 escalation_started。
// 触发事件更新，说明上一轮升级已经结束，需要开新周期。
func (e *Engine) needsStart(ctx context.Context, incidentID pgtype.UUID) (bool, error) {
	var lastTrigger, lastStart pgtype.Timestamptz
	err := e.db.QueryRow(ctx, `
		select
		  (select created_at from incident_events
		    where incident_id = $1
		      and (
		        action in ('triggered', 'create', 'reopened', 'unsuppressed', 'unack', 'snooze_expired')
		        or (
		          action = 'storm'
		          and not exists (
		            select 1 from incident_events started
		            where started.incident_id = $1
		              and started.action = 'escalation_started'
		          )
		        )
		      )
		    order by created_at desc, id desc limit 1),
		  (select created_at from incident_events
		    where incident_id = $1 and action = 'escalation_started'
		    order by created_at desc, id desc limit 1)
	`, incidentID).Scan(&lastTrigger, &lastStart)
	if err != nil {
		return false, err
	}
	if !lastTrigger.Valid {
		return !lastStart.Valid, nil
	}
	if !lastStart.Valid {
		return true, nil
	}
	return lastTrigger.Time.After(lastStart.Time), nil
}

// nextCycle 返回即将开始的升级周期号，等于已启动次数加一。
func (e *Engine) nextCycle(ctx context.Context, incidentID pgtype.UUID) (int, error) {
	n, err := e.currentCycle(ctx, incidentID)
	if err != nil {
		return 0, err
	}
	return n + 1, nil
}

// currentCycle 用 escalation_started 事件次数表示当前周期。过期 escalate 任务靠它对齐后丢弃。
func (e *Engine) currentCycle(ctx context.Context, incidentID pgtype.UUID) (int, error) {
	var n int
	err := e.db.QueryRow(ctx, `
		select count(*) from incident_events
		where incident_id = $1 and action = 'escalation_started'
	`, incidentID).Scan(&n)
	return n, err
}

// currentCycleLoop 读取当前周期，以及该周期最近一次 notified 事件里的 loop，供手动 NotifyStep 对齐。
func (e *Engine) currentCycleLoop(ctx context.Context, incidentID pgtype.UUID, step int) (int, int, error) {
	cycle, err := e.currentCycle(ctx, incidentID)
	if err != nil {
		return 0, 0, err
	}
	if cycle == 0 {
		cycle = 1
	}
	loop := 0
	var lastLoop pgtype.Int4
	_ = e.db.QueryRow(ctx, `
		select coalesce((detail->>'loop')::int, 0)
		from incident_events
		where incident_id = $1 and action = 'notified' and coalesce((detail->>'cycle')::int, 0) = $2
		order by created_at desc, id desc
		limit 1
	`, incidentID, cycle).Scan(&lastLoop)
	if lastLoop.Valid {
		loop = int(lastLoop.Int32)
	}
	_ = step
	return cycle, loop, nil
}

// alreadyNotified 按周期、轮次、步骤和原因查时间线，避免同一轮通知重复写 notified 事件。
func (e *Engine) alreadyNotified(ctx context.Context, incidentID pgtype.UUID, step, loop, cycle int, reason string) (bool, error) {
	var n int
	err := e.db.QueryRow(ctx, `
		select count(*) from incident_events
		where incident_id = $1
		  and action = 'notified'
		  and coalesce((detail->>'step')::int, 0) = $2
		  and coalesce((detail->>'loop')::int, 0) = $3
		  and coalesce((detail->>'cycle')::int, 0) = $4
		  and coalesce(detail->>'reason', '') = $5
	`, incidentID, step, loop, cycle, reason).Scan(&n)
	return n > 0, err
}

// writeEvent 往故障时间线追加一条系统事件，后续幂等判断和 UI 展示都读这张表。
func (e *Engine) writeEvent(ctx context.Context, incidentID pgtype.UUID, action string, detail map[string]any) error {
	raw, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	_, err = e.queries.CreateIncidentEvent(ctx, sqlc.CreateIncidentEventParams{
		IncidentID: incidentID,
		Source:     "system",
		Action:     action,
		Detail:     raw,
	})
	return err
}

// waitForStep 取某一步的等待秒数；未配置或找不到该步时用 defaultWaitSeconds。
func waitForStep(steps []sqlc.EscalationStep, step int) int32 {
	for _, item := range steps {
		if int(item.StepOrder) == step {
			if item.WaitSeconds > 0 {
				return item.WaitSeconds
			}
			return defaultWaitSeconds
		}
	}
	return defaultWaitSeconds
}

// lastStepOrder 返回步骤里最大的 step_order；没有步骤时当作 1。
func lastStepOrder(steps []sqlc.EscalationStep) int {
	last := 0
	for _, item := range steps {
		if int(item.StepOrder) > last {
			last = int(item.StepOrder)
		}
	}
	if last == 0 {
		return 1
	}
	return last
}

// firstStepOrder 返回步骤里最小的 step_order；没有步骤时当作 1。
func firstStepOrder(steps []sqlc.EscalationStep) int {
	first := 0
	for _, item := range steps {
		if first == 0 || int(item.StepOrder) < first {
			first = int(item.StepOrder)
		}
	}
	if first == 0 {
		return 1
	}
	return first
}

// dedup 去掉空用户 ID 和重复项，避免同一个人收到多条相同通知。
func dedup(users []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(users))
	for _, user := range users {
		if user == "" {
			continue
		}
		if _, ok := seen[user]; ok {
			continue
		}
		seen[user] = struct{}{}
		out = append(out, user)
	}
	return out
}

// toRotateSchedule 把数据库排班行转成 rotate 包计算值班人所需的结构。
func toRotateSchedule(row sqlc.Schedule) schedule.Schedule {
	out := schedule.Schedule{
		Rotation:     row.Rotation,
		Participants: make([]string, 0, len(row.Participants)),
		StartsAt:     row.StartsAt.Time,
	}
	if row.IntervalHours.Valid {
		out.IntervalHours = int(row.IntervalHours.Int32)
	}
	for _, id := range row.Participants {
		out.Participants = append(out.Participants, formatUUID(id))
	}
	return out
}

func toScheduleLayers(rows []sqlc.ScheduleLayer) []schedule.Layer {
	out := make([]schedule.Layer, 0, len(rows))
	for _, row := range rows {
		item := toRotateSchedule(sqlc.Schedule{
			Rotation:      row.Rotation,
			IntervalHours: row.IntervalHours,
			Participants:  row.Participants,
			StartsAt:      row.StartsAt,
		})
		out = append(out, schedule.Layer{
			Name:        row.Name,
			Schedule:    item,
			StartHour:   int(row.StartHour),
			EndHour:     int(row.EndHour),
			WeekdayMask: int(row.WeekdayMask),
		})
	}
	return out
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func hoursCover(start, end string, now time.Time) bool {
	if start == "" || end == "" {
		return true
	}
	current := now.Format("15:04")
	if start <= end {
		return current >= start && current < end
	}
	return current >= start || current < end
}

// toRotateOverrides 把换班记录转成 rotate 包使用的 Override 列表。
func toRotateOverrides(rows []sqlc.ScheduleOverride) []schedule.Override {
	out := make([]schedule.Override, 0, len(rows))
	for _, row := range rows {
		out = append(out, schedule.Override{
			UserID:   formatUUID(row.UserID),
			StartsAt: row.StartsAt.Time,
			EndsAt:   row.EndsAt.Time,
		})
	}
	return out
}

// parseUUID 把字符串解析成 pgtype.UUID。
func parseUUID(s string) (pgtype.UUID, error) {
	var id pgtype.UUID
	if err := id.Scan(s); err != nil {
		return pgtype.UUID{}, err
	}
	return id, nil
}

// formatUUID 把 UUID 格式化成带连字符的小写字符串；无效值返回空串。
func formatUUID(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	b := id.Bytes
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
