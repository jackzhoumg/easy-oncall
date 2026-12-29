package feishu

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackzhoumg/easy-oncall/internal/notify"
)

const defaultAPIBase = "https://open.feishu.cn"

// AppConfig 是飞书应用渠道的配置。VerificationToken 校验事件来源；EncryptKey 非空时请求体会加密。
type AppConfig struct {
	AppID             string
	AppSecret         string
	VerificationToken string
	EncryptKey        string
	APIBase           string
	Client            *http.Client
}

// App 是飞书应用消息渠道。发送交互卡片，并用 message_id 在状态变化时 PATCH 更新原卡片。
type App struct {
	cfg       AppConfig
	mu        sync.Mutex
	token     string
	tokenExp  time.Time
	lastMsgID string
}

// NewApp 创建飞书应用渠道。APIBase 为空时走官方域名；测试可改成假服务器。
func NewApp(cfg AppConfig) *App {
	if cfg.APIBase == "" {
		if notify.FeishuAPIBase != "" {
			cfg.APIBase = notify.FeishuAPIBase
		} else {
			cfg.APIBase = defaultAPIBase
		}
	}
	cfg.Client = notify.HTTPClient(cfg.Client)
	return &App{cfg: cfg}
}

// LastExternalID 返回最近一次发送成功的 message_id，后续 PATCH 更新原卡片要用它。
func (a *App) LastExternalID() string { return a.lastMsgID }

// Send 向指定 open_id 发送交互卡片，按钮 value 里带故障 ID、动作和 version。
func (a *App) Send(ctx context.Context, msg notify.Message) error {
	token, err := a.tenantToken(ctx)
	if err != nil {
		return err
	}
	card := interactiveCard(msg)
	payload := map[string]any{
		"receive_id": msg.FeishuOpenID,
		"msg_type":   "interactive",
		"content":    card,
	}
	var out struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			MessageID string `json:"message_id"`
		} `json:"data"`
	}
	if err := a.doJSON(ctx, http.MethodPost, "/open-apis/im/v1/messages?receive_id_type=open_id", token, payload, &out); err != nil {
		return err
	}
	if out.Code != 0 {
		return fmt.Errorf("feishu app: %d %s", out.Code, out.Msg)
	}
	a.lastMsgID = out.Data.MessageID
	return nil
}

// Update 用 message_id PATCH 原卡片，让按钮状态跟上故障最新状态。
func (a *App) Update(ctx context.Context, msg notify.Message) error {
	token, err := a.tenantToken(ctx)
	if err != nil {
		return err
	}
	payload := map[string]any{
		"content": interactiveCard(msg),
	}
	var out struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := a.doJSON(ctx, http.MethodPatch, "/open-apis/im/v1/messages/"+msg.ExternalID, token, payload, &out); err != nil {
		return err
	}
	if out.Code != 0 {
		return fmt.Errorf("feishu app update: %d %s", out.Code, out.Msg)
	}
	return nil
}

// interactiveCard 组装飞书交互卡片 JSON。按钮带 version，回调时做乐观锁校验。
func interactiveCard(msg notify.Message) string {
	card := map[string]any{
		"config": map[string]any{"wide_screen_mode": true},
		"header": map[string]any{
			"title": map[string]any{"tag": "plain_text", "content": msg.Title},
		},
		"elements": []map[string]any{
			{"tag": "div", "text": map[string]any{"tag": "plain_text", "content": fmt.Sprintf("%s · %s %s", msg.Severity, notify.StatusLabel(msg.Status), msg.Status)}},
			{"tag": "action", "actions": []map[string]any{
				cardButton("认领", "ack", msg),
				cardButton("延时", "snooze", msg),
				cardButton("关闭", "resolve", msg),
			}},
		},
	}
	raw, _ := json.Marshal(card)
	return string(raw)
}

// cardButton 生成一个卡片按钮。value 会在用户点击后原样回到回调接口。
func cardButton(label, action string, msg notify.Message) map[string]any {
	return map[string]any{
		"tag":  "button",
		"text": map[string]any{"tag": "plain_text", "content": label},
		"type": "primary",
		"value": map[string]any{
			"incident_id": msg.IncidentID,
			"action":      action,
			"version":     msg.Version,
		},
	}
}

// ParseCallback 解析飞书事件。
// 若配置了 EncryptKey，先校验请求签名，再解密 encrypt 字段。
// VerificationToken 用恒定时间比较；url_verification 时返回 challenge 给飞书完成地址校验。
func (a *App) ParseCallback(r *http.Request) (notify.Action, error) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return notify.Action{}, err
	}
	// 配置了 EncryptKey 时先验请求签名，再解密 encrypt 字段。
	if a.cfg.EncryptKey != "" {
		if err := verifyFeishuSignature(r, a.cfg.EncryptKey, body); err != nil {
			return notify.Action{}, err
		}
	}
	var envelope map[string]any
	if err := json.Unmarshal(body, &envelope); err != nil {
		return notify.Action{}, err
	}
	if enc, _ := envelope["encrypt"].(string); enc != "" {
		plain, err := decryptFeishu(a.cfg.EncryptKey, enc)
		if err != nil {
			return notify.Action{}, err
		}
		if err := json.Unmarshal([]byte(plain), &envelope); err != nil {
			return notify.Action{}, err
		}
	}
	token := stringField(envelope, "token")
	if token == "" {
		if header, ok := envelope["header"].(map[string]any); ok {
			token = stringField(header, "token")
		}
	}
	// VerificationToken 用恒定时间比较，避免通过耗时猜测 token。
	if a.cfg.VerificationToken == "" || token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(a.cfg.VerificationToken)) != 1 {
		return notify.Action{}, fmt.Errorf("invalid feishu token")
	}
	if stringField(envelope, "type") == "url_verification" {
		return notify.Action{Challenge: stringField(envelope, "challenge"), Source: "feishu"}, nil
	}
	return parseFeishuAction(envelope)
}

// parseFeishuAction 从卡片回调里取出操作人 open_id、故障 ID、动作和 version。
func parseFeishuAction(envelope map[string]any) (notify.Action, error) {
	event, _ := envelope["event"].(map[string]any)
	if event == nil {
		event = envelope
	}
	openID := ""
	if operator, ok := event["operator"].(map[string]any); ok {
		openID = stringField(operator, "open_id")
	}
	if openID == "" {
		openID = stringField(event, "open_id")
	}
	actionMap, _ := event["action"].(map[string]any)
	value := map[string]any{}
	if actionMap != nil {
		if v, ok := actionMap["value"].(map[string]any); ok {
			value = v
		}
	}
	incidentID := stringField(value, "incident_id")
	actionType := stringField(value, "action")
	if incidentID == "" || actionType == "" {
		return notify.Action{}, fmt.Errorf("unrecognized feishu callback")
	}
	version := intField(value, "version")
	duration := intField(value, "duration_minutes")
	return notify.Action{
		IncidentID:      incidentID,
		Type:            actionType,
		IMUserID:        openID,
		Version:         version,
		DurationMinutes: duration,
		Source:          "feishu",
	}, nil
}

// tenantToken 获取并缓存飞书 tenant_access_token。提前 60 秒过期，并用 mutex 避免并发刷新。
func (a *App) tenantToken(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.token != "" && time.Now().Before(a.tokenExp) {
		return a.token, nil
	}
	payload := map[string]any{"app_id": a.cfg.AppID, "app_secret": a.cfg.AppSecret}
	var out struct {
		Code              int    `json:"code"`
		Msg               string `json:"msg"`
		TenantAccessToken string `json:"tenant_access_token"`
		Expire            int    `json:"expire"`
	}
	if err := a.doJSON(ctx, http.MethodPost, "/open-apis/auth/v3/tenant_access_token/internal", "", payload, &out); err != nil {
		return "", err
	}
	if out.Code != 0 || out.TenantAccessToken == "" {
		return "", fmt.Errorf("feishu token: %d %s", out.Code, out.Msg)
	}
	a.token = out.TenantAccessToken
	exp := out.Expire
	if exp <= 0 {
		exp = 7200
	}
	a.tokenExp = time.Now().Add(time.Duration(exp-60) * time.Second)
	return a.token, nil
}

// doJSON 调用飞书开放接口。token 非空时带 Authorization: Bearer。
func (a *App) doJSON(ctx context.Context, method, path, token string, payload any, dest any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(a.cfg.APIBase, "/")+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := a.cfg.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return json.Unmarshal(body, dest)
}

// verifyFeishuSignature 校验 X-Lark-Signature：SHA256(timestamp + nonce + encryptKey + body)。
func verifyFeishuSignature(r *http.Request, encryptKey string, body []byte) error {
	timestamp := r.Header.Get("X-Lark-Request-Timestamp")
	nonce := r.Header.Get("X-Lark-Request-Nonce")
	sig := r.Header.Get("X-Lark-Signature")
	if timestamp == "" || nonce == "" || sig == "" {
		return fmt.Errorf("missing feishu signature")
	}
	sum := sha256.Sum256([]byte(timestamp + nonce + encryptKey + string(body)))
	want := hex.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(strings.ToLower(sig)), []byte(want)) != 1 {
		return fmt.Errorf("invalid feishu signature")
	}
	return nil
}

// decryptFeishu 用 SHA256(encryptKey) 作为 AES-256 密钥，密文前 16 字节是 IV，其后是 AES-CBC 数据。
func decryptFeishu(encryptKey, encrypt string) (string, error) {
	if encryptKey == "" {
		return "", fmt.Errorf("missing feishu encrypt key")
	}
	sum := sha256.Sum256([]byte(encryptKey))
	raw, err := base64.StdEncoding.DecodeString(encrypt)
	if err != nil {
		return "", err
	}
	if len(raw) < aes.BlockSize {
		return "", fmt.Errorf("invalid feishu ciphertext")
	}
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return "", err
	}
	iv, data := raw[:aes.BlockSize], raw[aes.BlockSize:]
	if len(data)%aes.BlockSize != 0 {
		return "", fmt.Errorf("invalid feishu ciphertext")
	}
	plain := make([]byte, len(data))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, data)
	plain, err = pkcs7Unpad(plain)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// pkcs7Unpad 去掉 AES-CBC 解密后的 PKCS7 填充。
func pkcs7Unpad(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("invalid padding")
	}
	n := int(data[len(data)-1])
	if n == 0 || n > len(data) {
		return nil, fmt.Errorf("invalid padding")
	}
	return data[:len(data)-n], nil
}

// stringField 从 JSON 对象读取字符串字段。
func stringField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	switch v := m[key].(type) {
	case string:
		return v
	default:
		return ""
	}
}

// intField 从 JSON 对象读取整数。encoding/json 默认把数字解成 float64。
func intField(m map[string]any, key string) int {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	default:
		return 0
	}
}
