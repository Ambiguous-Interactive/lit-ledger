// Package netutil provides helpers for validating network addresses.
package netutil

import (
	"net"
	"strings"
)

// ValidHostname reports whether hostname is an IP literal without brackets
// or a DNS name in ASCII form without a trailing dot.
func ValidHostname(hostname string) bool {
	if ip := net.ParseIP(hostname); ip != nil {
		return true
	}

	if strings.HasSuffix(hostname, ".") {
		return false
	}
	if len(hostname) > 253 {
		return false
	}

	labels := strings.Split(hostname, ".")
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}

		for _, ch := range label {
			isUpper := ch >= 'A' && ch <= 'Z'
			isLower := ch >= 'a' && ch <= 'z'
			isDigit := ch >= '0' && ch <= '9'
			if isUpper || isLower || isDigit || ch == '-' {
				continue
			}
			return false
		}
	}

	return true
}
