package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"os"
	"testing"
	"time"
)

func TestRetentionOptIn(t *testing.T) {
	for _, name := range []string{"ADDR", "CA", "GRANTS", "SCHEDULE"} {
		t.Setenv("RECEIVER_RETENTION_"+name, "")
	}
	for _, flag := range []string{"", "false"} {
		t.Setenv("RECEIVER_RETENTION_SCHEDULE", flag)
		if addr, _, _, scheduled, err := retentionConfig(); err != nil || addr != "" || scheduled {
			t.Fatal("retention enabled by default")
		}
	}
	for _, flag := range []string{"true", "1", "TRUE"} {
		t.Setenv("RECEIVER_RETENTION_SCHEDULE", flag)
		if _, _, _, _, err := retentionConfig(); err == nil {
			t.Fatal("accepted incomplete scheduler config")
		}
	}
}

func TestRetentionLoopbackOnly(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, ca, ca, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err = os.WriteFile(dir+"/ca", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(dir+"/grants", []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RECEIVER_RETENTION_CA", dir+"/ca")
	t.Setenv("RECEIVER_RETENTION_GRANTS", dir+"/grants")
	t.Setenv("RECEIVER_RETENTION_SCHEDULE", "")
	for _, addr := range []string{"0.0.0.0:9444", "[::]:9444", "localhost:9444", "127.0.0.1:0"} {
		t.Setenv("RECEIVER_RETENTION_ADDR", addr)
		if _, _, _, _, err = retentionConfig(); err == nil {
			t.Fatal(addr)
		}
	}
	t.Setenv("RECEIVER_RETENTION_ADDR", "127.0.0.1:9444")
	for flag, want := range map[string]bool{"": false, "false": false, "true": true} {
		t.Setenv("RECEIVER_RETENTION_SCHEDULE", flag)
		if addr, _, _, got, err := retentionConfig(); err != nil || addr == "" || got != want {
			t.Fatal(flag, err)
		}
	}
	if err = os.WriteFile(dir+"/grants", []byte("[{}]"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err = retentionConfig(); err == nil {
		t.Fatal("accepted malformed grant")
	}
}
