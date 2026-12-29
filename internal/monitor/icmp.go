package monitor

import (
	"fmt"
	"net"
	"os"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

// runICMP 发送一次 Echo。容器里通常需要 NET_RAW；没权限时返回 permission_denied。
func runICMP(spec map[string]any, timeout time.Duration) CheckResult {
	host, _ := spec["host"].(string)
	if host == "" {
		return CheckResult{OK: false, Error: "missing_host"}
	}
	dst, err := net.ResolveIPAddr("ip4", host)
	if err != nil {
		return CheckResult{OK: false, Error: err.Error()}
	}
	conn, err := icmp.ListenPacket("ip4:icmp", "0.0.0.0")
	if err != nil {
		return CheckResult{OK: false, Error: "permission_denied"}
	}
	defer conn.Close()
	msg := icmp.Message{
		Type: ipv4.ICMPTypeEcho,
		Code: 0,
		Body: &icmp.Echo{ID: os.Getpid() & 0xffff, Seq: 1, Data: []byte("easy-oncall")},
	}
	payload, err := msg.Marshal(nil)
	if err != nil {
		return CheckResult{OK: false, Error: err.Error()}
	}
	start := time.Now()
	if _, err := conn.WriteTo(payload, dst); err != nil {
		return CheckResult{OK: false, Error: err.Error()}
	}
	_ = conn.SetReadDeadline(time.Now().Add(timeout))
	buf := make([]byte, 1500)
	n, _, err := conn.ReadFrom(buf)
	latency := int(time.Since(start).Milliseconds())
	if err != nil {
		return CheckResult{OK: false, LatencyMS: latency, Error: err.Error()}
	}
	parsed, err := icmp.ParseMessage(1, buf[:n])
	if err != nil {
		return CheckResult{OK: false, LatencyMS: latency, Error: err.Error()}
	}
	if parsed.Type != ipv4.ICMPTypeEchoReply {
		return CheckResult{OK: false, LatencyMS: latency, Error: fmt.Sprintf("icmp_type_%v", parsed.Type)}
	}
	return CheckResult{OK: true, LatencyMS: latency}
}
