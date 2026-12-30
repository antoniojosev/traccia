package botnet

import "testing"

func TestDetector(t *testing.T) {
	d, err := New(" 13.57.148.0/24, 2001:db8::/32 ")
	if err != nil {
		t.Fatal(err)
	}
	for ip, want := range map[string]bool{
		"66.249.74.12": true, "13.57.148.9": true, "::ffff:13.57.148.9": true, "2001:db8::1": true,
		"13.57.149.9": false, "190.142.61.1": false, "": false, "nonsense": false,
	} {
		if got := d.IsBot(ip); got != want {
			t.Errorf("%q: got %v, want %v", ip, got, want)
		}
	}
	if _, err := New("13.57.148.0"); err == nil {
		t.Error("an address without a prefix length should be rejected")
	}
}
