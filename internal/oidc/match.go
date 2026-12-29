package oidc

import (
	"fmt"
	"strings"
)

// ClaimNames 从 ID Token / UserInfo 里取出角色或团队名称。
// 单个字符串保持原样，不按逗号拆分；数组里的非字符串会被丢掉。名称去首尾空格并去重。
func ClaimNames(claims map[string]any, field string) []string {
	if field == "" || claims == nil {
		return nil
	}
	raw, ok := claims[field]
	if !ok || raw == nil {
		return nil
	}
	seen := map[string]struct{}{}
	var names []string
	add := func(value string) {
		name := strings.TrimSpace(value)
		if name == "" {
			return
		}
		if _, exists := seen[name]; exists {
			return
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	switch value := raw.(type) {
	case string:
		add(value)
	case []string:
		for _, item := range value {
			add(item)
		}
	case []any:
		for _, item := range value {
			text, ok := item.(string)
			if !ok {
				continue
			}
			add(text)
		}
	}
	return names
}

// MapRole 把身份源返回的角色名映射成 Easy Oncall 的单一角色。
// Admin / admin 对应管理员；Responder、Viewer、member 对应普通成员。
// 同时命中多个时取更高权限的 admin，因为本平台一个用户只有一个角色。
func MapRole(names []string) (string, bool) {
	matchedMember := false
	for _, name := range names {
		switch name {
		case "Admin", "admin":
			return "admin", true
		case "Responder", "Viewer", "member":
			matchedMember = true
		}
	}
	if matchedMember {
		return "member", true
	}
	return "", false
}

// ValidateMatchFields 按 FlashDuty 规则检查成员匹配字段：必须能配邮箱，或同时配用户名和手机号。
func ValidateMatchFields(emailClaim, usernameClaim, phoneClaim string) error {
	if strings.TrimSpace(emailClaim) != "" {
		return nil
	}
	if strings.TrimSpace(usernameClaim) != "" && strings.TrimSpace(phoneClaim) != "" {
		return nil
	}
	return fmt.Errorf("email claim, or both username and phone claims, are required")
}

// ClaimString 读取单个字符串 claim。数字等非字符串会被忽略。
func ClaimString(claims map[string]any, field string) string {
	if field == "" || claims == nil {
		return ""
	}
	value, ok := claims[field]
	if !ok || value == nil {
		return ""
	}
	text, ok := value.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(text)
}
