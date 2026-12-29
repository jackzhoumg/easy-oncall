package deliver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackzhoumg/easy-oncall/internal/crypto"
	"github.com/jackzhoumg/easy-oncall/internal/notify"
	"github.com/jackzhoumg/easy-oncall/internal/notify/feishu"
	"github.com/jackzhoumg/easy-oncall/internal/notify/wecom"
	"github.com/jackzhoumg/easy-oncall/internal/store"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

type NotifyPayload struct {
	IncidentID string `json:"incident_id"`
	UserID     string `json:"user_id"`
	Step       int    `json:"step"`
	Loop       int    `json:"loop"`
	Cycle      int    `json:"cycle"`
	Reason     string `json:"reason"`
}

type Sender struct {
	db          *store.DB
	queries     *sqlc.Queries
	key         []byte
	client      *http.Client
	RetryDelays []time.Duration
}

func NewSender(db *store.DB, key []byte) *Sender {
	return &Sender{
		db:          db,
		queries:     sqlc.New(db),
		key:         key,
		client:      notify.HTTPClient(nil),
		RetryDelays: []time.Duration{time.Second, 2 * time.Second, 4 * time.Second},
	}
}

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

func (s *Sender) FinalAttempt(attempts int) bool {
	n := len(s.RetryDelays)
	if n == 0 {
		n = 3
	}
	return attempts > n
}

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
	if inc.Status == "Suppressed" || inc.Status == "Resolved" {
		return nil
	}
	user, err := s.queries.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	svc, err := s.queries.GetService(ctx, inc.ServiceID)
	if err != nil {
		return err
	}
	policy, err := s.queries.GetEscalationPolicy(ctx, svc.EscalationPolicyID)
	if err != nil {
		return err
	}
	msg := messageFrom(inc, user)
	appCh, groupCh, err := s.policyChannels(ctx, policy)
	if err != nil {
		return err
	}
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
	if appErr != nil {
		_ = s.writeEvent(ctx, payload.IncidentID, "notify_fallback", map[string]any{
			"user_id": payload.UserID,
			"error":   appErr.Error(),
		})
		if appCh != nil {
			s.recordDelivery(ctx, inc.ID, appCh.ID, user.ID, "", "failed")
		}
	}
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

func (s *Sender) SyncIncident(ctx context.Context, incidentID string) error {
	incID, err := parseUUID(incidentID)
	if err != nil {
		return err
	}
	inc, err := s.queries.GetIncident(ctx, incID)
	if err != nil {
		return err
	}
	svc, err := s.queries.GetService(ctx, inc.ServiceID)
	if err != nil {
		return err
	}
	policy, err := s.queries.GetEscalationPolicy(ctx, svc.EscalationPolicyID)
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
		msg := messageFrom(inc, user)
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
			msg := notifyStatusMessage(inc)
			_ = channel.Update(ctx, msg)
		}
	}
	_ = appCh
	return nil
}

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

func (s *Sender) OpenChannel(row sqlc.NotificationChannel) (notify.Channel, error) {
	return s.openChannel(row)
}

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

func (s *Sender) recordDelivery(ctx context.Context, incidentID, channelID, userID pgtype.UUID, externalID, status string) {
	_, _ = s.queries.CreateNotificationDelivery(ctx, sqlc.CreateNotificationDeliveryParams{
		IncidentID: incidentID,
		ChannelID:  channelID,
		UserID:     userID,
		ExternalID: optionalText(externalID),
		Status:     status,
	})
}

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

func messageFrom(inc sqlc.Incident, user sqlc.User) notify.Message {
	return notify.Message{
		IncidentID:   formatUUID(inc.ID),
		Title:        inc.Title,
		Severity:     inc.Severity,
		Status:       inc.Status,
		Version:      int(inc.Version),
		UserID:       formatUUID(user.ID),
		WeComUserID:  textOrEmpty(user.WecomUserid),
		FeishuOpenID: textOrEmpty(user.FeishuOpenID),
		Phone:        textOrEmpty(user.Phone),
		DisplayName:  user.DisplayName,
	}
}

func notifyStatusMessage(inc sqlc.Incident) notify.Message {
	return notify.Message{
		IncidentID: formatUUID(inc.ID),
		Title:      inc.Title,
		Severity:   inc.Severity,
		Status:     inc.Status,
		Version:    int(inc.Version),
		Kind:       "status",
	}
}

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

func externalID(ch notify.Channel) string {
	if v, ok := ch.(interface{ LastExternalID() string }); ok {
		return v.LastExternalID()
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func parseUUID(s string) (pgtype.UUID, error) {
	var id pgtype.UUID
	if err := id.Scan(s); err != nil {
		return pgtype.UUID{}, err
	}
	return id, nil
}

func formatUUID(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	b := id.Bytes
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func optionalText(v string) pgtype.Text {
	if v == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: v, Valid: true}
}

func textOrEmpty(v pgtype.Text) string {
	if !v.Valid {
		return ""
	}
	return v.String
}
