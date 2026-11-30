package plugin

import "testing"

func TestValidateAddress(t *testing.T) {
	ok := []string{"192.168.1.50", "10.0.0.7", "172.16.4.2", "172.31.255.254", "127.0.0.1", "::1", "fd00::5"}
	bad := []string{
		"", " ", "8.8.8.8", "1.1.1.1", "172.32.0.1", "172.15.0.1", "169.254.169.254", "0.0.0.0", "224.0.0.1",
		"255.255.255.255", "fe80::1", "2001:db8::1", "terminal.local", "example.com", "localhost",
		"http://192.168.1.5", "192.168.1.5:20007", "192.168.1.5/x", "192.168.1.5 ", "[::1]", "192.168.1.5%eth0",
		"::ffff:8.8.8.8", "300.1.1.1", "192.168.1", "fd00::5%en0",
	}
	for _, h := range ok {
		if err := validateAddress(h, 20007); err != nil {
			t.Errorf("%q should be accepted: %v", h, err)
		}
	}
	for _, h := range bad {
		if err := validateAddress(h, 20007); err == nil {
			t.Errorf("%q should be refused", h)
		}
	}
	for _, p := range []int{0, -1, 65536, 70000} {
		if err := validateAddress("192.168.1.5", p); err == nil {
			t.Errorf("port %d should be refused", p)
		}
	}
	// IPv4-mapped private is the same address as the private v4.
	if err := validateAddress("::ffff:192.168.1.5", 20007); err != nil {
		t.Errorf("v4-mapped private refused: %v", err)
	}
}
