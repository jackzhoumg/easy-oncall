package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jackzhoumg/easy-oncall/internal/monitor"
)

// Probe 只出站连接控制面：注册、拉任务、执行检查、上报结果和心跳。
// 业务集群不必为拨测开放入口。
func main() {
	apiURL := getenv("EASYONCALL_API_URL", "http://127.0.0.1:8080")
	registerToken := os.Getenv("EASYONCALL_PROBE_REGISTER_TOKEN")
	credential := os.Getenv("EASYONCALL_PROBE_CREDENTIAL")
	credFile := os.Getenv("EASYONCALL_PROBE_CREDENTIAL_FILE")
	if credential == "" && credFile != "" {
		if raw, err := os.ReadFile(credFile); err == nil {
			credential = strings.TrimSpace(string(raw))
		}
	}
	if credential == "" {
		if registerToken == "" {
			log.Fatal("EASYONCALL_PROBE_REGISTER_TOKEN or EASYONCALL_PROBE_CREDENTIAL is required")
		}
		cred, err := register(apiURL, registerToken)
		if err != nil {
			log.Fatal(err)
		}
		credential = cred
		// 注册令牌只能用一次。把长期凭证写到文件，容器重启后才能继续拉任务。
		if credFile != "" {
			if err := os.WriteFile(credFile, []byte(credential), 0o600); err != nil {
				log.Printf("save credential: %v", err)
			}
		}
	}

	client := &http.Client{Timeout: 15 * time.Second}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		if err := heartbeat(client, apiURL, credential); err != nil {
			log.Printf("heartbeat: %v", err)
		}
		if err := runOnce(client, apiURL, credential); err != nil {
			log.Printf("run: %v", err)
		}
		<-ticker.C
	}
}

func register(apiURL, token string) (string, error) {
	body, _ := json.Marshal(map[string]string{"token": token})
	resp, err := http.Post(apiURL+"/api/v1/probes/register", "application/json", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("register status %d: %s", resp.StatusCode, raw)
	}
	var out struct {
		Credential string `json:"credential"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", err
	}
	return out.Credential, nil
}

func heartbeat(client *http.Client, apiURL, credential string) error {
	req, _ := http.NewRequest(http.MethodPost, apiURL+"/api/v1/probes/heartbeat", nil)
	req.Header.Set("Authorization", "Bearer "+credential)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("heartbeat status %d", resp.StatusCode)
	}
	return nil
}

type jobsResponse struct {
	AllowPrivateTargets bool `json:"allow_private_targets"`
	Monitors            []struct {
		ID              string          `json:"id"`
		Type            string          `json:"type"`
		Spec            json.RawMessage `json:"spec"`
		IntervalSeconds int             `json:"interval_seconds"`
		TimeoutSeconds  int             `json:"timeout_seconds"`
		LastCheckedAt   string          `json:"last_checked_at"`
	} `json:"monitors"`
	Tests []struct {
		ID             string          `json:"id"`
		Type           string          `json:"type"`
		Spec           json.RawMessage `json:"spec"`
		TimeoutSeconds int             `json:"timeout_seconds"`
	} `json:"tests"`
}

func runOnce(client *http.Client, apiURL, credential string) error {
	req, _ := http.NewRequest(http.MethodGet, apiURL+"/api/v1/probes/jobs", nil)
	req.Header.Set("Authorization", "Bearer "+credential)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("jobs status %d: %s", resp.StatusCode, raw)
	}
	var jobs jobsResponse
	if err := json.Unmarshal(raw, &jobs); err != nil {
		return err
	}
	results := make([]map[string]any, 0)
	now := time.Now().UTC()
	for _, test := range jobs.Tests {
		spec := map[string]any{}
		_ = json.Unmarshal(test.Spec, &spec)
		got := monitor.RunCheck(monitor.CheckRequest{
			Type: test.Type, Spec: spec, Timeout: time.Duration(test.TimeoutSeconds) * time.Second, AllowPrivate: jobs.AllowPrivateTargets,
		})
		results = append(results, map[string]any{
			"test_id": test.ID, "ok": got.OK, "latency_ms": got.LatencyMS, "error": got.Error, "detail": got.Detail,
		})
	}
	for _, mon := range jobs.Monitors {
		if due, err := checkDue(mon.LastCheckedAt, mon.IntervalSeconds, now); err == nil && !due {
			continue
		}
		spec := map[string]any{}
		_ = json.Unmarshal(mon.Spec, &spec)
		got := monitor.RunCheck(monitor.CheckRequest{
			Type: mon.Type, Spec: spec, Timeout: time.Duration(mon.TimeoutSeconds) * time.Second, AllowPrivate: jobs.AllowPrivateTargets,
		})
		results = append(results, map[string]any{
			"monitor_id": mon.ID, "ok": got.OK, "latency_ms": got.LatencyMS, "error": got.Error, "detail": got.Detail,
			"checked_at": now.Format(time.RFC3339Nano),
		})
	}
	if len(results) == 0 {
		return nil
	}
	payload, _ := json.Marshal(map[string]any{"results": results})
	post, _ := http.NewRequest(http.MethodPost, apiURL+"/api/v1/probes/results", bytes.NewReader(payload))
	post.Header.Set("Authorization", "Bearer "+credential)
	post.Header.Set("Content-Type", "application/json")
	res, err := client.Do(post)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(res.Body)
		return fmt.Errorf("results status %d: %s", res.StatusCode, body)
	}
	return nil
}

// checkDue 判断 Monitor 是否到了下一次检查时间。从未检查过则立刻执行。
func checkDue(lastCheckedAt string, intervalSeconds int, now time.Time) (bool, error) {
	if lastCheckedAt == "" {
		return true, nil
	}
	ts, err := time.Parse(time.RFC3339Nano, lastCheckedAt)
	if err != nil {
		ts, err = time.Parse(time.RFC3339, lastCheckedAt)
		if err != nil {
			return true, err
		}
	}
	if intervalSeconds <= 0 {
		intervalSeconds = 30
	}
	return now.Sub(ts) >= time.Duration(intervalSeconds)*time.Second, nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
