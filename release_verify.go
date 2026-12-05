package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type ReleaseManifest struct {
	Version string            `json:"version"`
	Files   map[string]string `json:"files"`
}

func verifyRelease(manifest, signature, pubkey, artifact string) error {
	info, e := os.Stat(manifest)
	if e != nil || info.Size() > 1<<20 {
		return fmt.Errorf("missing/oversize manifest")
	}
	raw, e := os.ReadFile(manifest)
	if e != nil {
		return e
	}
	readKey := func(path string, n int) ([]byte, error) {
		i, e := os.Stat(path)
		if e != nil || i.Size() > 4096 {
			return nil, fmt.Errorf("missing/oversize key or signature")
		}
		b, e := os.ReadFile(path)
		if e != nil {
			return nil, e
		}
		v, e := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
		if e != nil || len(v) != n {
			return nil, fmt.Errorf("invalid base64 key/signature")
		}
		return v, nil
	}
	sig, e := readKey(signature, ed25519.SignatureSize)
	if e != nil {
		return e
	}
	pub, e := readKey(pubkey, ed25519.PublicKeySize)
	if e != nil {
		return e
	}
	if !ed25519.Verify(ed25519.PublicKey(pub), raw, sig) {
		return fmt.Errorf("manifest signature verification failed")
	}
	var v ReleaseManifest
	if e = json.Unmarshal(raw, &v); e != nil || v.Version == "" || len(v.Files) == 0 {
		return fmt.Errorf("invalid manifest")
	}
	expected, ok := v.Files[filepath.Base(artifact)]
	if !ok || len(expected) != 64 {
		return fmt.Errorf("artifact absent from signed manifest")
	}
	f, e := os.Open(artifact)
	if e != nil {
		return e
	}
	defer f.Close()
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil {
		return e
	}
	if !strings.EqualFold(expected, hex.EncodeToString(h.Sum(nil))) {
		return fmt.Errorf("artifact digest mismatch")
	}
	return nil
}
