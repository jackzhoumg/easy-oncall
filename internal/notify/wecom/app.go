package wecom

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackzhoumg/easy-oncall/internal/notify"
)

const defaultAPIBase = "https://qyapi.weixin.qq.com"

type AppConfig struct {
	CorpID         string
	AgentID        string
	Secret         string
	Token          string
	EncodingAESKey string
	APIBase        string
	Client         *http.Client
}

type App struct {
	cfg       AppConfig
	mu        sync.Mutex
	token     string
	tokenExp  time.Time
	lastMsgID string
}

func NewApp(cfg AppConfig) *App {
	if cfg.APIBase == "" {
		if notify.WeComAPIBase != "" {
			cfg.APIBase = notify.WeComAPIBase
		} else {
			cfg.APIBase = defaultAPIBase
		}
	}
	cfg.Client = notify.HTTPClient(cfg.Client)
	return &App{cfg: cfg}
}

func (a *App) LastExternalID() string { return a.lastMsgID }

func (a *App) Send(ctx context.Context, msg notify.Message) error {
	token, err := a.accessToken(ctx)
	if err != nil {
		return err
	}
	agentID, _ := strconv.Atoi(a.cfg.AgentID)
	payload := map[string]any{
		"touser":  msg.WeComUserID,
		"msgtype": "template_card",
		"agentid": agentID,
		"template_card": map[string]any{
			"card_type": "button_interaction",
			"main_title": map[string]any{
				"title": msg.Title,
				"desc":  fmt.Sprintf("%s · %s", msg.Severity, notify.StatusLabel(msg.Status)),
			},
			"task_id": wecomTaskID(msg),
			"button_list": []map[string]any{
				{"text": "认领", "style": 1, "key": wecomActionKey("ack", msg)},
				{"text": "延时", "style": 2, "key": wecomActionKey("snooze", msg)},
				{"text": "关闭", "style": 3, "key": wecomActionKey("resolve", msg)},
			},
		},
	}
	var out struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
		MsgID   string `json:"msgid"`
	}
	if err := a.postJSON(ctx, "/cgi-bin/message/send?access_token="+url.QueryEscape(token), payload, &out); err != nil {
		return err
	}
	if out.ErrCode != 0 {
		return fmt.Errorf("wecom app: %d %s", out.ErrCode, out.ErrMsg)
	}
	a.lastMsgID = out.MsgID
	return nil
}

func (a *App) Update(ctx context.Context, msg notify.Message) error {
	if msg.ResponseCode == "" {
		if msg.WeComUserID == "" {
			return fmt.Errorf("wecom app update missing recipient")
		}
		replacement := msg
		replacement.Kind = "status"
		return a.Send(ctx, replacement)
	}
	token, err := a.accessToken(ctx)
	if err != nil {
		return err
	}
	agentID, _ := strconv.Atoi(a.cfg.AgentID)
	payload := map[string]any{
		"userids":       []string{msg.WeComUserID},
		"agentid":       agentID,
		"response_code": msg.ResponseCode,
		"button": map[string]any{
			"replace_name": notify.StatusLabel(msg.Status),
		},
		"template_card": map[string]any{
			"card_type": "text_notice",
			"main_title": map[string]any{
				"title": msg.Title,
				"desc":  notify.StatusLabel(msg.Status) + " " + msg.Status,
			},
			"task_id": wecomTaskID(msg),
		},
	}
	var out struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := a.postJSON(ctx, "/cgi-bin/message/update_template_card?access_token="+url.QueryEscape(token), payload, &out); err != nil {
		return err
	}
	if out.ErrCode != 0 {
		return fmt.Errorf("wecom app update: %d %s", out.ErrCode, out.ErrMsg)
	}
	return nil
}

func (a *App) ParseCallback(r *http.Request) (notify.Action, error) {
	timestamp := r.URL.Query().Get("timestamp")
	nonce := r.URL.Query().Get("nonce")
	sig := r.URL.Query().Get("msg_signature")
	if r.Method == http.MethodGet {
		echo := r.URL.Query().Get("echostr")
		if SignWeCom(a.cfg.Token, timestamp, nonce, echo) != sig {
			return notify.Action{}, fmt.Errorf("invalid wecom signature")
		}
		plain, err := DecryptWeCom(a.cfg.EncodingAESKey, a.cfg.CorpID, echo)
		if err != nil {
			return notify.Action{}, err
		}
		return notify.Action{Echo: plain, Source: "wecom"}, nil
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return notify.Action{}, err
	}
	encrypt := extractXML(string(body), "Encrypt")
	if encrypt == "" {
		return notify.Action{}, fmt.Errorf("missing wecom encrypt")
	}
	if SignWeCom(a.cfg.Token, timestamp, nonce, encrypt) != sig {
		return notify.Action{}, fmt.Errorf("invalid wecom signature")
	}
	plain, err := DecryptWeCom(a.cfg.EncodingAESKey, a.cfg.CorpID, encrypt)
	if err != nil {
		return notify.Action{}, err
	}
	return parseWeComEvent(plain)
}

func parseWeComEvent(plain string) (notify.Action, error) {
	user := extractXML(plain, "FromUserName")
	key := extractXML(plain, "EventKey")
	taskID := extractXML(plain, "TaskId")
	actionType, incidentID, version := splitEventKey(key)
	if incidentID == "" {
		incidentID = incidentFromTaskID(taskID, user)
	}
	if version <= 0 {
		version = versionFromTaskID(taskID)
	}
	if actionType == "" {
		actionType = key
	}
	if actionType == "" || incidentID == "" {
		return notify.Action{}, fmt.Errorf("unrecognized wecom callback")
	}
	return notify.Action{
		IncidentID:   incidentID,
		Type:         actionType,
		IMUserID:     user,
		Version:      version,
		Source:       "wecom",
		ResponseCode: extractXML(plain, "ResponseCode"),
	}, nil
}

func splitEventKey(key string) (string, string, int) {
	parts := strings.Split(key, "|")
	if len(parts) >= 3 {
		version, _ := strconv.Atoi(parts[2])
		return parts[0], parts[1], version
	}
	if len(parts) == 2 {
		return parts[0], parts[1], 0
	}
	return key, "", 0
}

func wecomActionKey(action string, msg notify.Message) string {
	return action + "|" + msg.IncidentID + "|" + strconv.Itoa(msg.Version)
}

func versionFromTaskID(taskID string) int {
	if i := strings.LastIndex(taskID, "_v"); i > 0 {
		if n, err := strconv.Atoi(taskID[i+2:]); err == nil {
			return n
		}
	}
	return 0
}

func wecomTaskID(msg notify.Message) string {
	id := msg.IncidentID
	if msg.WeComUserID != "" {
		id += "_" + msg.WeComUserID
	}
	if msg.Version > 0 {
		id += "_v" + strconv.Itoa(msg.Version)
	}
	return id
}

func incidentFromTaskID(taskID, user string) string {
	if taskID == "" {
		return ""
	}
	if i := strings.LastIndex(taskID, "_v"); i > 0 {
		if _, err := strconv.Atoi(taskID[i+2:]); err == nil {
			taskID = taskID[:i]
		}
	}
	if user != "" && strings.HasSuffix(taskID, "_"+user) {
		return strings.TrimSuffix(taskID, "_"+user)
	}
	if i := strings.Index(taskID, "_"); i > 0 {
		return taskID[:i]
	}
	return taskID
}

func EncryptReply(encodingAESKey, corpID, token, timestamp, nonce, plain string) (string, error) {
	encrypt, err := EncryptWeCom(encodingAESKey, corpID, plain)
	if err != nil {
		return "", err
	}
	sig := SignWeCom(token, timestamp, nonce, encrypt)
	return "<xml><Encrypt><![CDATA[" + encrypt + "]]></Encrypt><MsgSignature><![CDATA[" + sig + "]]></MsgSignature><TimeStamp>" + timestamp + "</TimeStamp><Nonce><![CDATA[" + nonce + "]]></Nonce></xml>", nil
}

func extractXML(body, tag string) string {
	decoder := xml.NewDecoder(strings.NewReader(body))
	for {
		tok, err := decoder.Token()
		if err != nil {
			break
		}
		start, ok := tok.(xml.StartElement)
		if !ok || start.Name.Local != tag {
			continue
		}
		var value string
		if err := decoder.DecodeElement(&value, &start); err != nil {
			return ""
		}
		return strings.TrimSpace(value)
	}
	return ""
}

func (a *App) accessToken(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.token != "" && time.Now().Before(a.tokenExp) {
		return a.token, nil
	}
	u := fmt.Sprintf("%s/cgi-bin/gettoken?corpid=%s&corpsecret=%s", strings.TrimRight(a.cfg.APIBase, "/"), url.QueryEscape(a.cfg.CorpID), url.QueryEscape(a.cfg.Secret))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	resp, err := a.cfg.Client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var out struct {
		ErrCode     int    `json:"errcode"`
		ErrMsg      string `json:"errmsg"`
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", err
	}
	if out.ErrCode != 0 || out.AccessToken == "" {
		return "", fmt.Errorf("wecom token: %d %s", out.ErrCode, out.ErrMsg)
	}
	a.token = out.AccessToken
	exp := out.ExpiresIn
	if exp <= 0 {
		exp = 7200
	}
	a.tokenExp = time.Now().Add(time.Duration(exp-60) * time.Second)
	return a.token, nil
}

func (a *App) postJSON(ctx context.Context, path string, payload any, dest any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(a.cfg.APIBase, "/")+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.cfg.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return json.Unmarshal(body, dest)
}
