package deliver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/crypto"
	"github.com/jackzhoumg/easy-oncall/internal/escalate"
	"github.com/jackzhoumg/easy-oncall/internal/notify"
	"github.com/jackzhoumg/easy-oncall/internal/notify/feishu"
	"github.com/jackzhoumg/easy-oncall/internal/notify/wecom"
	"github.com/jackzhoumg/easy-oncall/internal/store"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

// NotifyPayload 是 notify 任务的 JSON 载荷，由升级引擎入队。
type NotifyPayload struct {
	IncidentID string `json:"incident_id"`
	UserID     string `json:"user_id"`
	Step       int    `json:"step"`
	Loop       int    `json:"loop"`
	Cycle      int    `json:"cycle"`
	Reason     string `json:"reason"`
}

// Sender 负责把 notify 任务真正发到企业微信/飞书。
// MasterKey 用来解密渠道密钥；RetryDelays 是失败后的退避间隔。
type Sender struct {
	db          *store.DB
	queries     *sqlc.Queries
	key         []byte
	client      *http.Client
	publicURL   string
	RetryDelays []time.Duration
}

// NewSender 创建通知发送器。key 是 32 字节 MasterKey，用来 AES-GCM 解密渠道密钥。
func NewSender(db *store.DB, key []byte) *Sender {
	return &Sender{
		db:          db,
		queries:     sqlc.New(db),
		key:         key,
		client:      notify.HTTPClient(nil),
		publicURL:   strings.TrimRight(strings.TrimSpace(os.Getenv("EASYONCALL_PUBLIC_URL")), "/"),
		RetryDelays: []time.Duration{time.Second, 2 * time.Second, 4 * time.Second},
	}
}

// incidentURL 拼出控制台里的故障现场页。没有 PUBLIC_URL 时不写链接，避免发出打不开的地址。
func (s *Sender) incidentURL(incidentID string) string {
	if s.publicURL == "" || incidentID == "" {
		return ""
	}
	return s.publicURL + "/incidents/" + incidentID
}

// RetryDelay 按尝试次数取退避时间，超出列表后固定用最后一档。这是指数退避的简化版。
func (s *Sender) RetryDelay(attempts int) time.Duration {
	delays := s.RetryDelays
	if len(delays) == 0 {
		delays = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}
	}
	idx := attempts - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(delays) {
		return delays[len(delays)-1]
	}
	return delays[idx]
}

// FinalAttempt 判断是否已超过退避次数。最后一次失败后不再重试，避免 notify 任务永远卡住。
func (s *Sender) FinalAttempt(attempts int) bool {
	n := len(s.RetryDelays)
	if n == 0 {
		n = 3
	}
	return attempts > n
}

// HandleNotify 处理一条 notify 任务。
// 未到最后一次尝试时把错误返回给队列以便重试；最后一次失败则记 notify_failed 并视为完成，避免任务永远卡住。
func (s *Sender) HandleNotify(ctx context.Context, raw json.RawMessage, attempts int) error {
	var payload NotifyPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return err
	}
	err := s.sendToUser(ctx, payload)
	if err == nil {
		return nil
	}
	if s.FinalAttempt(attempts) {
		_ = s.writeEvent(ctx, payload.IncidentID, "notify_failed", map[string]any{
			"user_id": payload.UserID,
			"reason":  payload.Reason,
			"error":   err.Error(),
		})
		return nil
	}
	return err
}

// sendToUser 按升级策略的应用渠道和群渠道发送。
// 应用消息失败时走 fallback：记 notify_fallback，再尽量发到群。
// 已静默或已关闭的故障直接跳过，避免过期任务继续打扰值班人。
func (s *Sender) sendToUser(ctx context.Context, payload NotifyPayload) error {
	incID, err := parseUUID(payload.IncidentID)
	if err != nil {
		return err
	}
	userID, err := parseUUID(payload.UserID)
	if err != nil {
		return err
	}
	inc, err := s.queries.GetIncident(ctx, incID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil
		}
		return err
	}
	// 过期任务：故障已静默或已关闭，直接跳过，不再打扰值班人。
	if inc.Status == "Suppressed" || inc.Status == "Resolved" {
		return nil
	}
	user, err := s.queries.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	policy, err := escalate.ResolveIncidentPolicy(ctx, s.queries, inc, time.Now().UTC())
	if err != nil {
		return err
	}
	msg := s.messageFrom(inc, user)
	msg.Title = applyMessageTemplate(policy.MessageTemplate, inc, msg.URL)
	appCh, groupCh, err := s.policyChannels(ctx, policy)
	if err != nil {
		return err
	}
	// fallback：找不到值班人且服务策略没配渠道时，改用内置 admin-only 策略的渠道。
	if payload.Reason == "no_notify_target" && appCh == nil && groupCh == nil {
		builtin, berr := s.queries.GetBuiltinEscalationPolicy(ctx)
		if berr != nil && berr != pgx.ErrNoRows {
			return berr
		}
		if berr == nil {
			appCh, groupCh, err = s.policyChannels(ctx, builtin)
			if err != nil {
				return err
			}
		}
	}
	if appCh == nil && groupCh == nil {
		return nil
	}

	// 先发应用消息（可交互卡片）。用户未绑定 IM 账号则跳过应用渠道。
	var appErr error
	sent := false
	if appCh != nil {
		if boundFor(*appCh, user) {
			channel, err := s.openChannel(*appCh)
			if err != nil {
				appErr = err
			} else if err := channel.Send(ctx, msg); err != nil {
				appErr = err
			} else {
				sent = true
				s.recordDelivery(ctx, inc.ID, appCh.ID, user.ID, externalID(channel), "sent")
			}
		}
	}
	// 应用消息失败时走 fallback：记 notify_fallback，再尽量发到群。
	if appErr != nil {
		_ = s.writeEvent(ctx, payload.IncidentID, "notify_fallback", map[string]any{
			"user_id": payload.UserID,
			"error":   appErr.Error(),
		})
		if appCh != nil {
			s.recordDelivery(ctx, inc.ID, appCh.ID, user.ID, "", "failed")
		}
	}
	// 群机器人作为补充或兜底。应用已成功时，群失败不再让整次通知失败。
	if groupCh != nil {
		channel, err := s.openChannel(*groupCh)
		if err != nil {
			if !sent {
				return err
			}
		} else if err := channel.Send(ctx, msg); err != nil {
			if !sent {
				if appErr != nil {
					return fmt.Errorf("%v; group: %w", appErr, err)
				}
				return err
			}
		} else {
			sent = true
			s.recordDelivery(ctx, inc.ID, groupCh.ID, user.ID, "", "sent")
			if groupCh.Type == "feishu_bot" && !feishu.CanMention(msg) {
				_ = s.writeEvent(ctx, payload.IncidentID, "mention_failed", map[string]any{
					"user_id": payload.UserID,
					"reason":  "user could not be @-mentioned",
				})
			}
		}
	}
	if sent {
		return nil
	}
	if appErr != nil {
		return appErr
	}
	if appCh != nil && !boundFor(*appCh, user) && groupCh == nil {
		return fmt.Errorf("user is not bound to app channel")
	}
	return nil
}

// SyncIncident 在故障状态变化后，更新已经发出去的应用卡片，并给群补一条状态跟进。
// 同步失败被忽略，因为状态同步是尽力而为，不应回滚已经成功的认领/关闭。
func (s *Sender) SyncIncident(ctx context.Context, incidentID string) error {
	incID, err := parseUUID(incidentID)
	if err != nil {
		return err
	}
	inc, err := s.queries.GetIncident(ctx, incID)
	if err != nil {
		return err
	}
	policy, err := escalate.ResolveIncidentPolicy(ctx, s.queries, inc, time.Now().UTC())
	if err != nil {
		return err
	}
	appCh, groupCh, err := s.policyChannels(ctx, policy)
	if err != nil {
		return err
	}
	deliveries, err := s.queries.ListNotificationDeliveriesByIncident(ctx, inc.ID)
	if err != nil {
		return err
	}
	for _, d := range deliveries {
		if d.Status != "sent" || !d.UserID.Valid {
			continue
		}
		user, err := s.queries.GetUserByID(ctx, d.UserID)
		if err != nil {
			continue
		}
		chRow, err := s.queries.GetNotificationChannel(ctx, d.ChannelID)
		if err != nil || !chRow.Enabled {
			continue
		}
		if chRow.Type != "wecom_app" && chRow.Type != "feishu_app" {
			continue
		}
		channel, err := s.openChannel(chRow)
		if err != nil {
			continue
		}
		msg := s.messageFrom(inc, user)
		msg.Kind = "status"
		if d.ExternalID.Valid {
			msg.ExternalID = d.ExternalID.String
		}
		if d.ResponseCode.Valid {
			msg.ResponseCode = d.ResponseCode.String
		}
		_ = channel.Update(ctx, msg)
	}
	// 群状态跟进需要 incidentID，才能核对时间线上是否发生过管理员兜底（no_notify_target）。
	groupChs, err := s.groupChannelsForSync(ctx, inc.ID, policy, appCh, groupCh, deliveries)
	if err != nil {
		return err
	}
	for _, ch := range groupChs {
		channel, err := s.openChannel(ch)
		if err == nil {
			msg := s.notifyStatusMessage(inc)
			_ = channel.Update(ctx, msg)
		}
	}
	_ = appCh
	return nil
}

// groupChannelsForSync 决定状态同步时往哪些群发跟进。优先用已经成功投递过的群，避免打到从未收到告警的群。
func (s *Sender) groupChannelsForSync(ctx context.Context, incidentID pgtype.UUID, policy sqlc.EscalationPolicy, appCh, groupCh *sqlc.NotificationChannel, deliveries []sqlc.NotificationDelivery) ([]sqlc.NotificationChannel, error) {
	// 策略模式：群状态跟进优先跟随“已经成功发出去的群渠道”，这样状态变更会打到真正收到过告警的群。
	var out []sqlc.NotificationChannel
	seen := map[[16]byte]bool{}
	for _, d := range deliveries {
		if d.Status != "sent" {
			continue
		}
		chRow, err := s.queries.GetNotificationChannel(ctx, d.ChannelID)
		if err != nil || !chRow.Enabled {
			continue
		}
		if chRow.Type != "wecom_bot" && chRow.Type != "feishu_bot" {
			continue
		}
		if seen[chRow.ID.Bytes] {
			continue
		}
		seen[chRow.ID.Bytes] = true
		out = append(out, chRow)
	}
	if len(out) > 0 {
		return out, nil
	}
	// 没有成功群投递时，先用服务策略自己的群渠道；这与正常发送路径一致。
	if groupCh != nil {
		return []sqlc.NotificationChannel{*groupCh}, nil
	}
	// 服务策略配了应用渠道但没有群渠道，说明发送侧本来就不会发群消息，状态同步也不应另找群。
	if appCh != nil {
		return nil, nil
	}
	// 回退模式：服务策略既无应用也无群渠道时，不能一律改用内置策略群渠道。
	// sendToUser 只在 payload.Reason == "no_notify_target" 且服务策略无渠道时才走内置渠道；
	// 若升级仍解析到了通知对象，发送侧不会发群消息，状态同步也不能事后补发内置群跟进。
	builtin, err := s.queries.GetBuiltinEscalationPolicy(ctx)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	if builtin.ID == policy.ID {
		return nil, nil
	}
	fellBack, err := s.adminFallbackHappened(ctx, incidentID, builtin, deliveries)
	if err != nil {
		return nil, err
	}
	if !fellBack {
		return nil, nil
	}
	_, builtinGroup, err := s.policyChannels(ctx, builtin)
	if err != nil {
		return nil, err
	}
	if builtinGroup == nil {
		return nil, nil
	}
	return []sqlc.NotificationChannel{*builtinGroup}, nil
}

// adminFallbackHappened 判断这次故障是否真正走过管理员兜底。
// 证据二选一即可：时间线有 no_notify_target 事件，或已有成功投递打到内置策略的应用/群渠道。
// 前者覆盖“兜底已触发但群投递记录缺失”的情况；后者覆盖投递成功、事件偶发缺失的情况。
func (s *Sender) adminFallbackHappened(ctx context.Context, incidentID pgtype.UUID, builtin sqlc.EscalationPolicy, deliveries []sqlc.NotificationDelivery) (bool, error) {
	events, err := s.queries.ListIncidentEvents(ctx, incidentID)
	if err != nil {
		return false, err
	}
	for _, event := range events {
		if event.Action == "no_notify_target" {
			return true, nil
		}
	}
	builtinApp, builtinGroup, err := s.policyChannels(ctx, builtin)
	if err != nil {
		return false, err
	}
	for _, d := range deliveries {
		if d.Status != "sent" {
			continue
		}
		if builtinApp != nil && d.ChannelID.Bytes == builtinApp.ID.Bytes {
			return true, nil
		}
		if builtinGroup != nil && d.ChannelID.Bytes == builtinGroup.ID.Bytes {
			return true, nil
		}
	}
	return false, nil
}

// TestChannel 向指定用户发一条测试消息，用来验证渠道密钥和 IM 绑定是否可用。
func (s *Sender) TestChannel(ctx context.Context, channelID string, user sqlc.User) error {
	id, err := parseUUID(channelID)
	if err != nil {
		return err
	}
	row, err := s.queries.GetNotificationChannel(ctx, id)
	if err != nil {
		return err
	}
	msg := notify.Message{
		Title:        "Easy Oncall 测试通知",
		Severity:     "P3",
		Status:       "Triggered",
		DisplayName:  user.DisplayName,
		WeComUserID:  textOrEmpty(user.WecomUserid),
		FeishuOpenID: textOrEmpty(user.FeishuOpenID),
		Kind:         "test",
	}
	switch row.Type {
	case "wecom_app":
		if msg.WeComUserID == "" {
			return fmt.Errorf("admin is not bound to wecom")
		}
	case "feishu_app":
		if msg.FeishuOpenID == "" {
			return fmt.Errorf("admin is not bound to feishu")
		}
	}
	channel, err := s.openChannel(row)
	if err != nil {
		return err
	}
	return channel.Send(ctx, msg)
}

// OpenChannel 解密渠道并构造插件实现，供回调解析复用。
func (s *Sender) OpenChannel(row sqlc.NotificationChannel) (notify.Channel, error) {
	return s.openChannel(row)
}

// policyChannels 加载策略绑定的应用渠道和群渠道。渠道不存在或已禁用时当作未配置。
func (s *Sender) policyChannels(ctx context.Context, policy sqlc.EscalationPolicy) (*sqlc.NotificationChannel, *sqlc.NotificationChannel, error) {
	var appCh, groupCh *sqlc.NotificationChannel
	if policy.AppChannelID.Valid {
		row, err := s.queries.GetNotificationChannel(ctx, policy.AppChannelID)
		if err != nil && err != pgx.ErrNoRows {
			return nil, nil, err
		}
		if err == nil && row.Enabled {
			appCh = &row
		}
	}
	if policy.GroupChannelID.Valid {
		row, err := s.queries.GetNotificationChannel(ctx, policy.GroupChannelID)
		if err != nil && err != pgx.ErrNoRows {
			return nil, nil, err
		}
		if err == nil && row.Enabled {
			groupCh = &row
		}
	}
	return appCh, groupCh, nil
}

// openChannel 解密渠道密钥，再按 type 构造具体插件实现。这是策略模式的工厂方法。
func (s *Sender) openChannel(row sqlc.NotificationChannel) (notify.Channel, error) {
	plain, err := crypto.Decrypt(s.key, row.SecretCiphertext)
	if err != nil {
		return nil, err
	}
	secret := map[string]string{}
	if err := json.Unmarshal([]byte(plain), &secret); err != nil {
		secret["secret"] = plain
	}
	switch row.Type {
	case "wecom_bot":
		url := secret["webhook_url"]
		if url == "" {
			url = secret["secret"]
		}
		return wecom.NewBot(url, s.client), nil
	case "wecom_app":
		return wecom.NewApp(wecom.AppConfig{
			CorpID:         secret["corp_id"],
			AgentID:        secret["agent_id"],
			Secret:         firstNonEmpty(secret["secret"], secret["app_secret"]),
			Token:          secret["token"],
			EncodingAESKey: secret["encoding_aes_key"],
			APIBase:        notify.WeComAPIBase,
			Client:         s.client,
		}), nil
	case "feishu_bot":
		url := secret["webhook_url"]
		if url == "" {
			url = secret["secret"]
		}
		return feishu.NewBot(url, secret["secret"], s.client), nil
	case "feishu_app":
		return feishu.NewApp(feishu.AppConfig{
			AppID:             firstNonEmpty(secret["app_id"], secret["secret"]),
			AppSecret:         firstNonEmpty(secret["app_secret"], secret["secret"]),
			VerificationToken: firstNonEmpty(secret["verification_token"], secret["token"]),
			EncryptKey:        secret["encrypt_key"],
			APIBase:           notify.FeishuAPIBase,
			Client:            s.client,
		}), nil
	default:
		return nil, fmt.Errorf("unknown channel type %s", row.Type)
	}
}

// recordDelivery 记下一次投递结果。应用消息的 externalID 用于后续更新卡片。
func (s *Sender) recordDelivery(ctx context.Context, incidentID, channelID, userID pgtype.UUID, externalID, status string) {
	_, _ = s.queries.CreateNotificationDelivery(ctx, sqlc.CreateNotificationDeliveryParams{
		IncidentID: incidentID,
		ChannelID:  channelID,
		UserID:     userID,
		ExternalID: optionalText(externalID),
		Status:     status,
	})
}

// writeEvent 往故障时间线追加通知相关事件，例如 notify_failed、notify_fallback。
func (s *Sender) writeEvent(ctx context.Context, incidentID, action string, detail map[string]any) error {
	id, err := parseUUID(incidentID)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	_, err = s.queries.CreateIncidentEvent(ctx, sqlc.CreateIncidentEventParams{
		IncidentID: id,
		Source:     "system",
		Action:     action,
		Detail:     raw,
	})
	return err
}

func applyMessageTemplate(template string, inc sqlc.Incident, url string) string {
	template = strings.TrimSpace(template)
	if template == "" {
		return inc.Title
	}
	replacer := strings.NewReplacer(
		"{{title}}", inc.Title,
		"{{severity}}", inc.Severity,
		"{{status}}", inc.Status,
		"{{url}}", url,
	)
	return replacer.Replace(template)
}

// messageFrom 把故障和目标用户组装成渠道无关的 Message。Version 会写进卡片按钮，回调时做乐观锁。
func (s *Sender) messageFrom(inc sqlc.Incident, user sqlc.User) notify.Message {
	id := formatUUID(inc.ID)
	return notify.Message{
		IncidentID:   id,
		Title:        inc.Title,
		Severity:     inc.Severity,
		Status:       inc.Status,
		Version:      int(inc.Version),
		UserID:       formatUUID(user.ID),
		WeComUserID:  textOrEmpty(user.WecomUserid),
		FeishuOpenID: textOrEmpty(user.FeishuOpenID),
		Phone:        textOrEmpty(user.Phone),
		DisplayName:  user.DisplayName,
		URL:          s.incidentURL(id),
	}
}

// notifyStatusMessage 组装群状态跟进消息，不针对某个具体用户。
func (s *Sender) notifyStatusMessage(inc sqlc.Incident) notify.Message {
	id := formatUUID(inc.ID)
	return notify.Message{
		IncidentID: id,
		Title:      inc.Title,
		Severity:   inc.Severity,
		Status:     inc.Status,
		Version:    int(inc.Version),
		Kind:       "status",
		URL:        s.incidentURL(id),
	}
}

// boundFor 判断用户是否绑定了该应用渠道所需的 IM 账号。群机器人不需要绑定。
func boundFor(ch sqlc.NotificationChannel, user sqlc.User) bool {
	switch ch.Type {
	case "wecom_app":
		return user.WecomUserid.Valid && user.WecomUserid.String != ""
	case "feishu_app":
		return user.FeishuOpenID.Valid && user.FeishuOpenID.String != ""
	default:
		return true
	}
}

// externalID 若渠道实现了 LastExternalID，则取出平台侧消息 ID。
func externalID(ch notify.Channel) string {
	if v, ok := ch.(interface{ LastExternalID() string }); ok {
		return v.LastExternalID()
	}
	return ""
}

// firstNonEmpty 返回第一个非空字符串，兼容渠道密钥 JSON 里的字段别名。
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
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

// SendHandoff 把换班提醒发到第一个已启用的群机器人。没有群渠道时直接返回。
func (s *Sender) SendHandoff(ctx context.Context, text string) error {
	rows, err := s.queries.ListNotificationChannels(ctx, sqlc.ListNotificationChannelsParams{Limit: 100, Offset: 0})
	if err != nil {
		return err
	}
	for _, row := range rows {
		if !row.Enabled {
			continue
		}
		if row.Type != "wecom_bot" && row.Type != "feishu_bot" {
			continue
		}
		channel, err := s.openChannel(row)
		if err != nil {
			return err
		}
		return channel.Send(ctx, notify.Message{Kind: "handoff", Title: text})
	}
	return nil
}

// optionalText 空字符串存成 SQL NULL。
func optionalText(v string) pgtype.Text {
	if v == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: v, Valid: true}
}

// textOrEmpty 把可空文本转成字符串，NULL 变成空串。
func textOrEmpty(v pgtype.Text) string {
	if !v.Valid {
		return ""
	}
	return v.String
}
