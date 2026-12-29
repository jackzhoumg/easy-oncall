// Package discover 把 Service / Ingress 注解翻译成 HTTP Monitor 草稿。
// 这是纯函数：不访问集群、不调平台 API，方便用单元测试锁住第三期的发现规则。
package discover

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	// Prefix 是自动发现注解的统一前缀。
	Prefix = "oncall.easy.dev/"
	// EnabledKey 必须显式写成 "true" 才会生成 Monitor。默认关闭，避免误扫整个集群。
	EnabledKey = Prefix + "enabled"
	// DiscoveredLabel 标在 Operator 自动创建的 Monitor CR 上，reconcile 时用来区分手写 CR。
	DiscoveredLabel = Prefix + "discovered"
)

// ServiceInput 是生成 Service Monitor 所需的最小信息。FirstPort 是 Service.spec.ports[0].port。
type ServiceInput struct {
	Namespace   string
	Name        string
	Annotations map[string]string
	FirstPort   int32
}

// IngressHost 是一条带 host 的 Ingress 规则。没有 host 的规则在调用方就被丢掉。
type IngressHost struct {
	Host string
	TLS  bool
}

// IngressInput 是生成 Ingress Monitor 所需的最小信息。
type IngressInput struct {
	Namespace   string
	Name        string
	Annotations map[string]string
	Hosts       []IngressHost
}

// MonitorDraft 是发现结果。Operator 再把它写成 Monitor CR，由 Monitor 控制器同步到平台。
type MonitorDraft struct {
	Name            string
	URL             string
	IntervalSeconds int32
	TimeoutSeconds  int32
	Severity        string
	Service         string
	Probes          []string
	ExpectStatus    []int
	Keyword         string
}

// IsEnabled 只有注解值为 "true" 才打开自动发现。
func IsEnabled(ann map[string]string) bool {
	return strings.TrimSpace(ann[EnabledKey]) == "true"
}

// ServiceMonitors 为带 enabled=true 的 Service 生成 1 个内网 HTTP Monitor。
func ServiceMonitors(in ServiceInput) []MonitorDraft {
	if !IsEnabled(in.Annotations) {
		return nil
	}
	scheme := annotation(in.Annotations, "scheme", "http")
	path := annotation(in.Annotations, "path", "/healthz")
	port := int(in.FirstPort)
	if raw := strings.TrimSpace(in.Annotations[Prefix+"port"]); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			port = n
		}
	}
	if port <= 0 {
		port = 80
	}
	url := fmt.Sprintf("%s://%s.%s.svc:%d%s", scheme, in.Name, in.Namespace, port, normalizePath(path))
	return []MonitorDraft{draft(in.Annotations, autoServiceName(in.Namespace, in.Name), url, in.Name, "in-cluster")}
}

// IngressMonitors 按 host 生成外网 HTTP Monitor。一个 Ingress 有 3 个 host 就生成 3 个。
func IngressMonitors(in IngressInput) []MonitorDraft {
	if !IsEnabled(in.Annotations) {
		return nil
	}
	path := annotation(in.Annotations, "path", "/")
	out := make([]MonitorDraft, 0, len(in.Hosts))
	seen := map[string]struct{}{}
	for _, host := range in.Hosts {
		h := strings.TrimSpace(host.Host)
		if h == "" {
			continue
		}
		if _, ok := seen[h]; ok {
			continue
		}
		seen[h] = struct{}{}
		schemeDefault := "http"
		portDefault := 80
		if host.TLS {
			schemeDefault = "https"
			portDefault = 443
		}
		scheme := annotation(in.Annotations, "scheme", schemeDefault)
		port := portDefault
		if raw := strings.TrimSpace(in.Annotations[Prefix+"port"]); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 {
				port = n
			}
		}
		url := fmt.Sprintf("%s://%s:%d%s", scheme, h, port, normalizePath(path))
		// 默认 80/443 时 URL 仍带端口，方便和手写 CR 做字符串比较；平台检查不依赖省略默认端口。
		out = append(out, draft(in.Annotations, autoIngressName(in.Namespace, in.Name, h), url, in.Name, "public"))
	}
	return out
}

// ConflictsWithHandwritten 判断手写 Monitor 的 URL 是否已经覆盖该目标。手写 CR 优先，不再生成自动 Monitor。
func ConflictsWithHandwritten(url string, handwrittenURLs []string) bool {
	want := strings.TrimSpace(url)
	for _, got := range handwrittenURLs {
		if strings.TrimSpace(got) == want {
			return true
		}
	}
	return false
}

func draft(ann map[string]string, name, url, defaultService, defaultProbe string) MonitorDraft {
	return MonitorDraft{
		Name:            name,
		URL:             url,
		IntervalSeconds: parseDurationSeconds(annotation(ann, "interval", "30s"), 30),
		TimeoutSeconds:  parseDurationSeconds(annotation(ann, "timeout", "5s"), 5),
		Severity:        annotation(ann, "severity", "P2"),
		Service:         annotation(ann, "service", defaultService),
		Probes:          splitCSV(annotation(ann, "probes", defaultProbe)),
		ExpectStatus:    parseStatuses(annotation(ann, "expect-status", "200")),
		Keyword:         strings.TrimSpace(ann[Prefix+"keyword"]),
	}
}

func annotation(ann map[string]string, key, fallback string) string {
	if v := strings.TrimSpace(ann[Prefix+key]); v != "" {
		return v
	}
	return fallback
}

func normalizePath(path string) string {
	if path == "" {
		return "/"
	}
	if !strings.HasPrefix(path, "/") {
		return "/" + path
	}
	return path
}

func autoServiceName(namespace, name string) string {
	return "auto-svc-" + dnsLabel(namespace) + "-" + dnsLabel(name)
}

func autoIngressName(namespace, name, host string) string {
	return "auto-ing-" + dnsLabel(namespace) + "-" + dnsLabel(name) + "-" + dnsLabel(host)
}

// dnsLabel 把命名空间、资源名、host 收成 Kubernetes 可用的 DNS 标签片段。
func dnsLabel(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	lastDash := false
	for _, r := range raw {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if ok {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "x"
	}
	return out
}

func parseDurationSeconds(raw string, fallback int32) int32 {
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return fallback
	}
	sec := int32(d / time.Second)
	if sec <= 0 {
		return fallback
	}
	return sec
}

func parseStatuses(raw string) []int {
	parts := splitCSV(raw)
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			continue
		}
		out = append(out, n)
	}
	if len(out) == 0 {
		return []int{200}
	}
	return out
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
