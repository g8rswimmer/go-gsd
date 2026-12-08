package worker

import (
	"net"
	"testing"
)

func TestWhichAddressesWebhooksMayNotReach(t *testing.T) {
	for ip, blocked := range map[string]bool{
		"127.0.0.1":       true, // loopback
		"::1":             true,
		"10.1.2.3":        true, // private
		"172.16.0.1":      true,
		"172.31.255.255":  true,
		"192.168.1.1":     true,
		"169.254.169.254": true, // the cloud metadata address
		"fe80::1":         true, // link-local
		"fd00::1":         true, // unique local
		"100.64.0.1":      true, // carrier-grade NAT
		"0.0.0.0":         true,
		"224.0.0.1":       true, // multicast
		"8.8.8.8":         false,
		"1.1.1.1":         false,
		"172.15.0.1":      false, // just outside 172.16/12
		"172.32.0.1":      false,
		"100.63.255.255":  false, // just outside 100.64/10
		"2606:4700::1111": false,
	} {
		if got := blockedAddress(net.ParseIP(ip)); got != blocked {
			t.Errorf("blockedAddress(%s) = %v, want %v", ip, got, blocked)
		}
	}
}
