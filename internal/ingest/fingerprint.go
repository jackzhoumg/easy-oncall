package ingest

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
)

// Fingerprint 计算告警指纹，用于去重和把重复告警归到同一故障。
// 指纹 = SHA-256(服务名 + 标题 + 排序后的 labels)。
// 先对 label key 排序，保证 map 遍历顺序不影响结果。
// ignore 里的标签（例如 instance、pod）不参与计算，否则同一故障会因实例不同被拆成很多条。
func Fingerprint(service, title string, labels map[string]string, ignore []string) string {
	skip := make(map[string]struct{}, len(ignore))
	for _, key := range ignore {
		skip[key] = struct{}{}
	}
	keys := make([]string, 0, len(labels))
	for key := range labels {
		if _, ignored := skip[key]; ignored {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var b strings.Builder
	b.WriteString(service)
	b.WriteByte(0)
	b.WriteString(title)
	for _, key := range keys {
		b.WriteByte(0)
		b.WriteString(key)
		b.WriteByte('=')
		b.WriteString(labels[key])
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}
