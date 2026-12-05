package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSignedReleaseVerification(t *testing.T) {
	dir := t.TempDir()
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(dir, "watchdog.exe")
	artifact := []byte("fixture executable bytes")
	os.WriteFile(p, artifact, 0600)
	hash := sha256.Sum256(artifact)
	raw, _ := json.Marshal(ReleaseManifest{"test", map[string]string{"watchdog.exe": hex.EncodeToString(hash[:])}})
	m, s, k := filepath.Join(dir, "manifest.json"), filepath.Join(dir, "sig.txt"), filepath.Join(dir, "pub.txt")
	os.WriteFile(m, raw, 0600)
	os.WriteFile(s, []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, raw))), 0600)
	os.WriteFile(k, []byte(base64.StdEncoding.EncodeToString(pub)), 0600)
	if e = verifyRelease(m, s, k, p); e != nil {
		t.Fatal(e)
	}
	os.WriteFile(p, []byte("tampered"), 0600)
	if verifyRelease(m, s, k, p) == nil {
		t.Fatal("tampered artifact accepted")
	}
}
