package monitor

import (
	"fmt"
	"net"
	"strings"
)

// CheckTarget 判断 Probe 是否允许探测该主机。
// 拨测如果能打到本机、链路本地或云 metadata，就可能变成 SSRF。
// allowPrivate 为 false 时，再额外拒绝 RFC1918 / CGNAT / IPv6 ULA。
func CheckTarget(host string, allowPrivate bool) error {
	host = strings.TrimSpace(host)
	if host == "" {
		return fmt.Errorf("target_denied")
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	ips, err := resolveHost(host)
	if err != nil {
		return err
	}
	for _, ip := range ips {
		if deniedAlways(ip) {
			return fmt.Errorf("target_denied")
		}
		if !allowPrivate && isPrivate(ip) {
			return fmt.Errorf("private_target_denied")
		}
	}
	return nil
}

// resolveHost 把主机名解析成 IP。已经是 IP 时不再查 DNS。
func resolveHost(host string) ([]net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, nil
	}
	addrs, err := net.LookupIP(host)
	if err != nil {
		return nil, err
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("target_denied")
	}
	return addrs, nil
}

// deniedAlways 拒绝任何 Probe 都不该打的地址：本机、未指定、链路本地、组播、云 metadata。
func deniedAlways(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil && ip4[0] == 169 && ip4[1] == 254 && ip4[2] == 169 && ip4[3] == 254 {
		return true
	}
	return false
}

// isPrivate 识别内网地址。external Probe 默认不能打这些目标。
func isPrivate(ip net.IP) bool {
	if ip.IsPrivate() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		// 100.64.0.0/10 是运营商级 NAT（CGNAT），也不应当成公网目标。
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return true
		}
	}
	return false
}
