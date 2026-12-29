package controller

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	oncallv1 "github.com/jackzhoumg/easy-oncall/operator/api/v1alpha1"
	"github.com/jackzhoumg/easy-oncall/operator/internal/platform"
)

const finalizerName = "oncall.easy.dev/sync"

func parseSeconds(raw string, fallback int32) int32 {
	if raw == "" {
		return fallback
	}
	if n, err := strconv.Atoi(raw); err == nil && n > 0 {
		return int32(n)
	}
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

func lookupServiceID(c *platform.Client, name string) (string, error) {
	items, err := platform.ListAll[platform.NamedID](c, "/api/v1/services")
	if err != nil {
		return "", err
	}
	id := platform.FindIDByName(items, name)
	if id == "" {
		return "", fmt.Errorf("service %q not found; create it in UI or Terraform first", name)
	}
	return id, nil
}

func lookupProbeIDs(c *platform.Client, names []string) ([]string, error) {
	items, err := platform.ListAll[platform.NamedID](c, "/api/v1/probes")
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(names))
	for _, name := range names {
		id := platform.FindIDByName(items, name)
		if id == "" {
			return nil, fmt.Errorf("probe %q not found", name)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func monitorBody(mon *oncallv1.Monitor, serviceID string, probeIDs []string) map[string]any {
	spec := map[string]any{}
	switch mon.Spec.Type {
	case "http", "https":
		if mon.Spec.HTTP != nil {
			spec["url"] = mon.Spec.HTTP.URL
			if mon.Spec.HTTP.Method != "" {
				spec["method"] = mon.Spec.HTTP.Method
			}
			if len(mon.Spec.HTTP.ExpectedStatus) > 0 {
				spec["expected_status"] = mon.Spec.HTTP.ExpectedStatus
			}
			if mon.Spec.HTTP.Keyword != "" {
				spec["keyword"] = mon.Spec.HTTP.Keyword
			}
		}
	case "tcp":
		if mon.Spec.TCP != nil {
			spec["host"] = mon.Spec.TCP.Host
			spec["port"] = mon.Spec.TCP.Port
		}
	case "dns":
		if mon.Spec.DNS != nil {
			spec["name"] = mon.Spec.DNS.Name
			spec["record_type"] = mon.Spec.DNS.RecordType
			if spec["record_type"] == "" {
				spec["record_type"] = "A"
			}
		}
	case "icmp", "ping":
		if mon.Spec.ICMP != nil {
			spec["host"] = mon.Spec.ICMP.Host
		}
	case "ssl":
		if mon.Spec.SSL != nil {
			spec["host"] = mon.Spec.SSL.Host
			if mon.Spec.SSL.Port > 0 {
				spec["port"] = mon.Spec.SSL.Port
			}
		}
	}
	kind := mon.Spec.Type
	if kind == "https" {
		kind = "http"
	}
	if kind == "ping" {
		kind = "icmp"
	}
	severity := mon.Spec.Alert.Severity
	if severity == "" {
		severity = "P2"
	}
	return map[string]any{
		"name":              mon.Namespace + "-" + mon.Name,
		"type":              kind,
		"spec":              spec,
		"service_id":        serviceID,
		"severity":          severity,
		"interval_seconds":  parseSeconds(mon.Spec.Interval, 30),
		"timeout_seconds":   parseSeconds(mon.Spec.Timeout, 5),
		"fail_threshold":    3,
		"recover_threshold": 2,
		"probe_ids":         probeIDs,
	}
}

func httpURL(mon oncallv1.Monitor) string {
	if mon.Spec.HTTP == nil {
		return ""
	}
	return strings.TrimSpace(mon.Spec.HTTP.URL)
}
