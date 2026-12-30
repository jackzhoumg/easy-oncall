package ingest

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Matcher 是接入侧的一条标签匹配。Op 支持 eq / neq / regex。
type Matcher struct {
	Key   string `json:"key"`
	Op    string `json:"op"`
	Value string `json:"value"`
}

// ApplyFieldMapping 按接入配置把上游字段抄到标准 webhook 字段。已有标准字段不覆盖。
func ApplyFieldMapping(payload any, mappingJSON []byte) (any, error) {
	if len(mappingJSON) == 0 || string(mappingJSON) == "{}" || string(mappingJSON) == "null" {
		return payload, nil
	}
	mapping := map[string]string{}
	if err := json.Unmarshal(mappingJSON, &mapping); err != nil {
		return nil, fmt.Errorf("invalid field_mapping")
	}
	raw, err := asMap(payload)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for k, v := range raw {
		out[k] = v
	}
	for dest, src := range mapping {
		dest = strings.TrimSpace(dest)
		src = strings.TrimSpace(src)
		if dest == "" || src == "" {
			continue
		}
		if existing := strings.TrimSpace(stringField(out, dest)); existing != "" {
			continue
		}
		if value := strings.TrimSpace(stringField(raw, src)); value != "" {
			out[dest] = value
		}
	}
	return out, nil
}

// EnrichLabels 把接入上配置的固定标签补进事件。已有同名标签保持上游值。
func EnrichLabels(labels map[string]string, extraJSON []byte) map[string]string {
	out := map[string]string{}
	for k, v := range labels {
		out[k] = v
	}
	if len(extraJSON) == 0 || string(extraJSON) == "{}" || string(extraJSON) == "null" {
		return out
	}
	extra := map[string]string{}
	if err := json.Unmarshal(extraJSON, &extra); err != nil {
		return out
	}
	for k, v := range extra {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if _, exists := out[k]; exists {
			continue
		}
		out[k] = v
	}
	return out
}

// ParseMatchers 解析接入过滤或路由规则。空数组表示没有条件。
func ParseMatchers(raw []byte) ([]Matcher, error) {
	if len(raw) == 0 || string(raw) == "[]" || string(raw) == "null" {
		return nil, nil
	}
	var matchers []Matcher
	if err := json.Unmarshal(raw, &matchers); err != nil {
		return nil, fmt.Errorf("invalid matchers")
	}
	return matchers, nil
}

// MatchLabels 判断标签是否满足全部 matcher。没有 matcher 时视为命中。
func MatchLabels(labels map[string]string, matchers []Matcher) bool {
	for _, matcher := range matchers {
		if !matchOne(labels, matcher) {
			return false
		}
	}
	return true
}

func matchOne(labels map[string]string, matcher Matcher) bool {
	key := strings.TrimSpace(matcher.Key)
	op := strings.ToLower(strings.TrimSpace(matcher.Op))
	if op == "" {
		op = "eq"
	}
	got := labels[key]
	switch op {
	case "eq":
		return got == matcher.Value
	case "neq":
		return got != matcher.Value
	case "regex":
		re, err := regexp.Compile(matcher.Value)
		if err != nil {
			return false
		}
		return re.MatchString(got)
	default:
		return false
	}
}
