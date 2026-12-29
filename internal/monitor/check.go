package monitor

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// CheckRequest 是一次拨测请求。Spec 来自 Monitor.spec JSON。
type CheckRequest struct {
	Type         string
	Spec         map[string]any
	Timeout      time.Duration
	AllowPrivate bool
}

// CheckResult 是一次拨测结果。Detail 给页面展示证书到期、解析结果等附加信息。
type CheckResult struct {
	OK        bool           `json:"ok"`
	LatencyMS int            `json:"latency_ms"`
	Error     string         `json:"error,omitempty"`
	Detail    map[string]any `json:"detail,omitempty"`
}

// RunCheck 先做地址策略，再按类型执行检查。
// 策略失败直接记失败，不会真的去连目标，避免 Probe 被当成内网扫描器。
func RunCheck(req CheckRequest) CheckResult {
	if req.Timeout <= 0 {
		req.Timeout = 5 * time.Second
	}
	host := targetHost(req.Type, req.Spec)
	if host != "" {
		if err := CheckTarget(host, req.AllowPrivate); err != nil {
			return CheckResult{OK: false, Error: err.Error()}
		}
	}
	switch req.Type {
	case "http", "https":
		return runHTTP(req.Spec, req.Timeout)
	case "tcp":
		return runTCP(req.Spec, req.Timeout)
	case "icmp":
		return runICMP(req.Spec, req.Timeout)
	case "dns":
		return runDNS(req.Spec, req.Timeout)
	case "ssl":
		return runSSL(req.Spec, req.Timeout)
	default:
		return CheckResult{OK: false, Error: "unsupported_type"}
	}
}

// targetHost 从不同类型的 spec 里取出要做策略检查的主机。
func targetHost(kind string, spec map[string]any) string {
	switch kind {
	case "http", "https":
		raw, _ := spec["url"].(string)
		u, err := url.Parse(raw)
		if err != nil {
			return ""
		}
		return u.Hostname()
	case "tcp", "icmp", "ssl":
		host, _ := spec["host"].(string)
		if host == "" {
			host, _ = spec["url"].(string)
		}
		if h, _, err := net.SplitHostPort(host); err == nil {
			return h
		}
		return host
	case "dns":
		return ""
	default:
		return ""
	}
}

// runHTTP 执行 HTTP/HTTPS 检查：状态码、关键字、JSON Path、延迟、可选证书。
func runHTTP(spec map[string]any, timeout time.Duration) CheckResult {
	rawURL, _ := spec["url"].(string)
	if rawURL == "" {
		return CheckResult{OK: false, Error: "missing_url"}
	}
	method, _ := spec["method"].(string)
	if method == "" {
		method = http.MethodGet
	}
	verifyTLS := true
	if v, ok := spec["verify_tls"].(bool); ok {
		verifyTLS = v
	}
	client := &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: !verifyTLS},
		},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	var bodyReader io.Reader
	if body, ok := spec["body"].(string); ok && body != "" {
		bodyReader = strings.NewReader(body)
	}
	httpReq, err := http.NewRequest(method, rawURL, bodyReader)
	if err != nil {
		return CheckResult{OK: false, Error: err.Error()}
	}
	if headers, ok := spec["headers"].(map[string]any); ok {
		for k, v := range headers {
			httpReq.Header.Set(k, fmt.Sprint(v))
		}
	}
	start := time.Now()
	resp, err := client.Do(httpReq)
	latency := int(time.Since(start).Milliseconds())
	if err != nil {
		return CheckResult{OK: false, LatencyMS: latency, Error: err.Error()}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	detail := map[string]any{"status_code": resp.StatusCode}

	if !statusAllowed(resp.StatusCode, spec["expected_status"]) {
		return CheckResult{OK: false, LatencyMS: latency, Error: "unexpected_status", Detail: detail}
	}
	if keyword, _ := spec["keyword"].(string); keyword != "" {
		contains := strings.Contains(string(body), keyword)
		absent, _ := spec["keyword_absent"].(bool)
		if absent && contains {
			return CheckResult{OK: false, LatencyMS: latency, Error: "keyword_present", Detail: detail}
		}
		if !absent && !contains {
			return CheckResult{OK: false, LatencyMS: latency, Error: "keyword_missing", Detail: detail}
		}
	}
	if path, _ := spec["json_path"].(string); path != "" {
		if !jsonPathEquals(body, path, spec["json_expect"]) {
			return CheckResult{OK: false, LatencyMS: latency, Error: "json_path_mismatch", Detail: detail}
		}
	}
	if maxLatency, ok := asInt(spec["max_latency_ms"]); ok && latency > maxLatency {
		return CheckResult{OK: false, LatencyMS: latency, Error: "latency_exceeded", Detail: detail}
	}
	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		cert := resp.TLS.PeerCertificates[0]
		detail["cert_expires_at"] = cert.NotAfter.UTC().Format(time.RFC3339)
		detail["cert_days_left"] = int(time.Until(cert.NotAfter).Hours() / 24)
	}
	return CheckResult{OK: true, LatencyMS: latency, Detail: detail}
}

// statusAllowed 判断状态码是否在期望列表中。未配置时期望 200-299。
func statusAllowed(code int, raw any) bool {
	list, ok := raw.([]any)
	if !ok || len(list) == 0 {
		return code >= 200 && code <= 299
	}
	for _, item := range list {
		if n, ok := asInt(item); ok && n == code {
			return true
		}
		if s, ok := item.(string); ok && s == "200-299" && code >= 200 && code <= 299 {
			return true
		}
	}
	return false
}

// jsonPathEquals 只支持 $.a.b 这种点路径，够拨测用，不必引入完整 JSONPath 引擎。
func jsonPathEquals(body []byte, path string, expect any) bool {
	var data any
	if err := json.Unmarshal(body, &data); err != nil {
		return false
	}
	path = strings.TrimPrefix(path, "$")
	path = strings.TrimPrefix(path, ".")
	cur := data
	if path != "" {
		for _, part := range strings.Split(path, ".") {
			obj, ok := cur.(map[string]any)
			if !ok {
				return false
			}
			cur = obj[part]
		}
	}
	return fmt.Sprint(cur) == fmt.Sprint(expect)
}

// runTCP 只检查能否建立 TCP 连接。
func runTCP(spec map[string]any, timeout time.Duration) CheckResult {
	addr, _ := spec["host"].(string)
	if addr == "" {
		return CheckResult{OK: false, Error: "missing_host"}
	}
	if _, _, err := net.SplitHostPort(addr); err != nil {
		port, _ := spec["port"].(string)
		if port == "" {
			if n, ok := asInt(spec["port"]); ok {
				port = fmt.Sprintf("%d", n)
			}
		}
		if port == "" {
			return CheckResult{OK: false, Error: "missing_port"}
		}
		addr = net.JoinHostPort(addr, port)
	}
	start := time.Now()
	conn, err := net.DialTimeout("tcp", addr, timeout)
	latency := int(time.Since(start).Milliseconds())
	if err != nil {
		return CheckResult{OK: false, LatencyMS: latency, Error: err.Error()}
	}
	_ = conn.Close()
	return CheckResult{OK: true, LatencyMS: latency}
}

// runDNS 查询记录。期望值为空时，只要解析成功就算通过。
func runDNS(spec map[string]any, timeout time.Duration) CheckResult {
	name, _ := spec["name"].(string)
	if name == "" {
		return CheckResult{OK: false, Error: "missing_name"}
	}
	qtype, _ := spec["record_type"].(string)
	if qtype == "" {
		qtype = "A"
	}
	// DNS 查询必须带超时，否则探测点会被慢解析拖死。
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	resolver := net.DefaultResolver
	start := time.Now()
	var values []string
	var err error
	switch strings.ToUpper(qtype) {
	case "A", "AAAA":
		var ips []net.IP
		ips, err = resolver.LookupIP(ctx, "ip", name)
		for _, ip := range ips {
			values = append(values, ip.String())
		}
	case "CNAME":
		var cname string
		cname, err = resolver.LookupCNAME(ctx, name)
		values = []string{strings.TrimSuffix(cname, ".")}
	case "MX":
		var mxs []*net.MX
		mxs, err = resolver.LookupMX(ctx, name)
		for _, mx := range mxs {
			values = append(values, strings.TrimSuffix(mx.Host, "."))
		}
	case "TXT":
		values, err = resolver.LookupTXT(ctx, name)
	default:
		return CheckResult{OK: false, Error: "unsupported_record_type"}
	}
	latency := int(time.Since(start).Milliseconds())
	if err != nil {
		return CheckResult{OK: false, LatencyMS: latency, Error: err.Error()}
	}
	detail := map[string]any{"values": values}
	expected := stringList(spec["expected"])
	if len(expected) == 0 {
		return CheckResult{OK: true, LatencyMS: latency, Detail: detail}
	}
	for _, want := range expected {
		for _, got := range values {
			if got == want {
				return CheckResult{OK: true, LatencyMS: latency, Detail: detail}
			}
		}
	}
	return CheckResult{OK: false, LatencyMS: latency, Error: "dns_mismatch", Detail: detail}
}

// runSSL 读取证书到期时间。过期算失败；临期信息放在 Detail 里给 worker 判定。
func runSSL(spec map[string]any, timeout time.Duration) CheckResult {
	host, _ := spec["host"].(string)
	if host == "" {
		return CheckResult{OK: false, Error: "missing_host"}
	}
	if _, _, err := net.SplitHostPort(host); err != nil {
		host = net.JoinHostPort(host, "443")
	}
	dialer := &net.Dialer{Timeout: timeout}
	start := time.Now()
	conn, err := tls.DialWithDialer(dialer, "tcp", host, &tls.Config{ServerName: strings.Split(host, ":")[0]})
	latency := int(time.Since(start).Milliseconds())
	if err != nil {
		return CheckResult{OK: false, LatencyMS: latency, Error: err.Error()}
	}
	defer conn.Close()
	certs := conn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return CheckResult{OK: false, LatencyMS: latency, Error: "no_certificate"}
	}
	days := int(time.Until(certs[0].NotAfter).Hours() / 24)
	detail := map[string]any{
		"cert_expires_at": certs[0].NotAfter.UTC().Format(time.RFC3339),
		"cert_days_left":  days,
	}
	if time.Now().After(certs[0].NotAfter) {
		return CheckResult{OK: false, LatencyMS: latency, Error: "certificate_expired", Detail: detail}
	}
	return CheckResult{OK: true, LatencyMS: latency, Detail: detail}
}

func asInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int32:
		return int(n), true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	default:
		return 0, false
	}
}

func stringList(v any) []string {
	switch items := v.(type) {
	case []string:
		return items
	case []any:
		out := make([]string, 0, len(items))
		for _, item := range items {
			out = append(out, fmt.Sprint(item))
		}
		return out
	default:
		return nil
	}
}
