package ingest

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
)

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
