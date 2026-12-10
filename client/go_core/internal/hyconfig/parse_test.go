package hyconfig

import (
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
)

func TestParseHysteria2URI(t *testing.T) {
	parsed, err := Parse(
		"hysteria2://test-auth@198.51.100.1:443/?obfs=salamander&obfs-password=test-obfs-secret#StreamPass",
		"",
		0,
	)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if parsed.ServerHost != "198.51.100.1:443" {
		t.Fatalf("server host = %q", parsed.ServerHost)
	}
	if parsed.Auth != "test-auth" {
		t.Fatalf("auth = %q", parsed.Auth)
	}
	if parsed.ObfsType != "salamander" {
		t.Fatalf("obfs = %q", parsed.ObfsType)
	}
	if parsed.ObfsPass != "test-obfs-secret" {
		t.Fatalf("obfs pass = %q", parsed.ObfsPass)
	}
}

func TestParseFallbackHostPort(t *testing.T) {
	parsed, err := Parse("", "relay.example.com", 8443)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if parsed.ServerHost != "relay.example.com:8443" {
		t.Fatalf("server host = %q", parsed.ServerHost)
	}
}

func TestParsePinSHA256ForcesSecure(t *testing.T) {
	parsed, err := Parse(
		"hysteria2://auth@198.51.100.1:443/?sni=relay.example&pinSHA256=aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899",
		"",
		0,
	)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if parsed.SNI != "relay.example" {
		t.Fatalf("sni = %q", parsed.SNI)
	}
	if parsed.PinSHA256 != "aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899" {
		t.Fatal("expected canonical hex fingerprint")
	}
}

func TestBuildClientConfigRequiresTLSVerification(t *testing.T) {
	cfg, _, err := BuildClientConfig("hysteria2://name@198.51.100.1:443/", "", 0)
	if err != nil || cfg.TLSConfig.InsecureSkipVerify || cfg.TLSConfig.ServerName != "198.51.100.1" {
		t.Fatalf("public CA validation must be the default: %v", err)
	}
	cfg, _, err = BuildClientConfig("", "198.51.100.1", 443)
	if err != nil || cfg.TLSConfig.InsecureSkipVerify {
		t.Fatalf("fallback host must use public CA validation: %v", err)
	}
	for _, query := range []string{"insecure=1", "insecure=true", "insecure=0&insecure=true", "pinSHA256=invalid", "pinSHA256="} {
		if _, _, err := BuildClientConfig("hy2://name@198.51.100.1:443/?"+query, "", 0); err == nil {
			t.Errorf("unsafe TLS parameters accepted: %s", query)
		}
	}
}

func TestParseUnsupportedScheme(t *testing.T) {
	_, err := Parse("https://example.com/secret-token", "", 0)
	if err == nil {
		t.Fatal("expected unsupported scheme error")
	}
	if got := err.Error(); got != `unsupported scheme "https"` {
		t.Fatalf("error must not include URI body, got %q", got)
	}
}

func TestNormalizeCertHash(t *testing.T) {
	expected := strings.Repeat("aabbccdd", 8)
	raw, err := hex.DecodeString(expected)
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{expected, strings.Repeat("AA:BB:cc:DD:", 7) + "AA:BB:cc:DD", base64.StdEncoding.EncodeToString(raw)} {
		if got := normalizeCertHash(input); got != expected {
			t.Errorf("normalizeCertHash(%q) = %q, want %q", input, got, expected)
		}
	}
}
