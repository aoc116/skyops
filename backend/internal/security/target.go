package security

import (
	"context"
	"errors"
	"net"
	"strings"
	"time"
)

var ErrUnsafeRemoteTarget = errors.New("unsafe remote target")

func ResolveSafeRemoteHost(ctx context.Context, host string) (string, error) {
	host = strings.TrimSpace(host)
	host = strings.Trim(host, "[]")
	if host == "" || strings.ContainsAny(host, "\r\n\t /\\@") {
		return "", ErrUnsafeRemoteTarget
	}

	if ip := net.ParseIP(host); ip != nil {
		if blockedRemoteIP(ip) {
			return "", ErrUnsafeRemoteTarget
		}
		return ip.String(), nil
	}

	lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	records, err := net.DefaultResolver.LookupIPAddr(lookupCtx, host)
	if err != nil || len(records) == 0 {
		return "", ErrUnsafeRemoteTarget
	}
	var selected net.IP
	for _, record := range records {
		if blockedRemoteIP(record.IP) {
			return "", ErrUnsafeRemoteTarget
		}
		if selected == nil {
			selected = record.IP
		}
	}
	if selected == nil {
		return "", ErrUnsafeRemoteTarget
	}
	return selected.String(), nil
}

func blockedRemoteIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() ||
		ip.IsUnspecified() ||
		ip.IsMulticast() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 169 && ip4[1] == 254 {
			return true
		}
	}
	return false
}
