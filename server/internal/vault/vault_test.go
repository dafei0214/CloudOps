package vault

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestEnvelopeRoundTrip(t *testing.T) {
	dir := t.TempDir()
	v, err := Open(filepath.Join(dir, "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	sec, dek, ver, err := v.Encrypt("p@ss-中文-🔑")
	if err != nil || ver != 1 {
		t.Fatal(err)
	}
	if strings.Contains(sec, "p@ss") {
		t.Fatal("ciphertext leaks plaintext")
	}
	got, err := v.Decrypt(sec, dek)
	if err != nil || got != "p@ss-中文-🔑" {
		t.Fatalf("got %q err %v", got, err)
	}
	// same plaintext encrypts differently (random DEK + nonce)
	sec2, _, _, _ := v.Encrypt("p@ss-中文-🔑")
	if sec2 == sec {
		t.Fatal("ciphertext not randomized")
	}
	// reopening with the same key file still decrypts
	v2, _ := Open(filepath.Join(dir, "master.key"))
	if got, _ := v2.Decrypt(sec, dek); got != "p@ss-中文-🔑" {
		t.Fatal("reopen failed")
	}
	// a different master key cannot decrypt
	v3, _ := Open(filepath.Join(t.TempDir(), "other.key"))
	if _, err := v3.Decrypt(sec, dek); err == nil {
		t.Fatal("foreign key decrypted secret")
	}
	// tampering is detected
	b := []byte(sec)
	b[len(b)-3] ^= 1
	if _, err := v.Decrypt(string(b), dek); err == nil {
		t.Fatal("tampered ciphertext accepted")
	}
}
