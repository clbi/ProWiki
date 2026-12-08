package httpx

import (
	"net"
	"testing"
)

func TestNonPublic(t *testing.T) {
	for ip, want := range map[string]bool{
		"8.8.8.8": false, "2001:4860:4860::8888": false, "100.63.255.255": false, "100.128.0.1": false,
		"127.0.0.1": true, "10.1.2.3": true, "192.168.0.1": true, "169.254.169.254": true, "::1": true, "fd00::1": true,
		"100.64.0.1": true, "100.127.255.254": true, "64:ff9b::a00:1": true, "64:ff9b:1::1": true, "0.0.0.0": true, "224.0.0.1": true,
	} {
		if got := NonPublic(net.ParseIP(ip)); got != want {
			t.Errorf("NonPublic(%s) = %v, want %v", ip, got, want)
		}
	}
	if !NonPublic(nil) {
		t.Error("an unparsable address must count as non-public")
	}
}
