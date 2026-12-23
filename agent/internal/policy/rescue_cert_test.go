package policy

import (
	"crypto/x509"
	"path/filepath"
	"testing"

	"homelab-agent/internal/config"
)

// curl built with mbedTLS, the default on OpenWrt, refuses certificates with an empty
// subject. The deploy script checks the rescue page with curl, so every update failed.
func TestRescueCertHasSubject(t *testing.T) {
	pair, err := RescueCert(filepath.Join(t.TempDir(), "rescue.pem"), "192.0.2.1:4443", &config.SiteConfig{GatewayIP: "192.0.2.1"})
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if cert.Subject.CommonName == "" || cert.VerifyHostname("192.0.2.1") != nil {
		t.Fatalf("subject %q, addresses %v", cert.Subject, cert.IPAddresses)
	}
}
