package livetv

import (
	"errors"
	"testing"
)

func TestValidateMediaFetchURL(t *testing.T) {
	t.Parallel()
	if err := ValidateMediaFetchURL("http://192.168.1.50/discover.json"); err != nil {
		t.Fatalf("LAN http should be allowed: %v", err)
	}
	if err := ValidateMediaFetchURL("https://guide.example/xmltv.xml"); err != nil {
		t.Fatalf("public https should be allowed: %v", err)
	}
	cases := []string{
		"file:///etc/passwd",
		"http://169.254.169.254/latest/meta-data/",
		"http://169.254.170.2/v2/credentials",
		"http://[fe80::1]/stream",
		"http://[64:ff9b::169.254.169.254]/latest/meta-data/",
		"http://[64:ff9b::127.0.0.1]/stream",
		"http://user:pass@192.168.1.1/lineup.json",
		"http://metadata.google.internal/",
		"http://metadata.google.internal./",
		"http://127.0.0.1/stream",
		"http://localhost/stream",
		"http://localhost./stream",
		"http://app.localhost/stream",
		"http://[::1]/stream",
		"http://[::ffff:127.0.0.1]/stream",
		"not a url",
	}
	for _, raw := range cases {
		err := ValidateMediaFetchURL(raw)
		if err == nil || !errors.Is(err, ErrInvalidArgument) {
			t.Fatalf("ValidateMediaFetchURL(%q) = %v, want ErrInvalidArgument", raw, err)
		}
	}
}

func TestValidatePublicMediaFetchURLRejectsPrivateIPs(t *testing.T) {
	t.Parallel()
	if err := ValidatePublicMediaFetchURL("https://cdn.example/stream.ts"); err != nil {
		t.Fatalf("public https should be allowed: %v", err)
	}
	for _, raw := range []string{
		"http://10.0.0.1/stream",
		"http://172.16.5.4/stream",
		"http://192.168.1.50/stream",
		"http://100.64.0.1/stream",
		"http://[fc00::1]/stream",
		"http://[fd12:3456::1]/stream",
		"http://[64:ff9b::10.0.0.1]/stream",
		"http://127.0.0.1/stream",
		"http://169.254.169.254/latest/meta-data",
	} {
		if err := ValidatePublicMediaFetchURL(raw); err == nil || !errors.Is(err, ErrInvalidArgument) {
			t.Fatalf("ValidatePublicMediaFetchURL(%q) = %v, want ErrInvalidArgument", raw, err)
		}
	}
}

func allowLoopbackMediaFetch(t *testing.T) {
	t.Helper()
	testingAllowLoopback = true
	t.Cleanup(func() { testingAllowLoopback = false })
}
