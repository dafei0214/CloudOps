// Package vault implements envelope encryption for stored credentials.
//
// Every secret gets its own random 256-bit data key (DEK). The secret is
// sealed with AES-256-GCM under the DEK, and the DEK is sealed under the
// master key (KEK). Only the KEK file must be protected/backed up offline;
// the database only ever holds ciphertext.
package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Vault struct {
	kek     []byte
	version int
}

// Open loads the master key from path, creating one (0400) if it does not exist.
func Open(path string) (*Vault, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, err
		}
		enc := base64.StdEncoding.EncodeToString(key)
		if err := os.WriteFile(path, []byte(enc+"\n"), 0o400); err != nil {
			return nil, err
		}
		return &Vault{kek: key, version: 1}, nil
	}
	if err != nil {
		return nil, err
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("invalid master key file %s: need base64 of 32 bytes", path)
	}
	return &Vault{kek: key, version: 1}, nil
}

func seal(key, plain []byte) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := gcm.Seal(nonce, nonce, plain, nil)
	return base64.StdEncoding.EncodeToString(out), nil
}

func open(key []byte, enc string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(raw) < gcm.NonceSize() {
		return nil, errors.New("ciphertext too short")
	}
	return gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
}

// Encrypt returns (secretEnc, dekEnc, keyVersion).
func (v *Vault) Encrypt(plain string) (string, string, int, error) {
	dek := make([]byte, 32)
	if _, err := rand.Read(dek); err != nil {
		return "", "", 0, err
	}
	sec, err := seal(dek, []byte(plain))
	if err != nil {
		return "", "", 0, err
	}
	wrapped, err := seal(v.kek, dek)
	if err != nil {
		return "", "", 0, err
	}
	return sec, wrapped, v.version, nil
}

func (v *Vault) Decrypt(secretEnc, dekEnc string) (string, error) {
	if secretEnc == "" {
		return "", nil
	}
	dek, err := open(v.kek, dekEnc)
	if err != nil {
		return "", fmt.Errorf("unwrap data key: %w", err)
	}
	p, err := open(dek, secretEnc)
	if err != nil {
		return "", fmt.Errorf("decrypt secret: %w", err)
	}
	return string(p), nil
}

// EncryptSimple seals small platform-internal values (e.g. MFA secrets) directly under the KEK.
func (v *Vault) EncryptSimple(plain string) (string, error) { return seal(v.kek, []byte(plain)) }

func (v *Vault) DecryptSimple(enc string) (string, error) {
	if enc == "" {
		return "", nil
	}
	b, err := open(v.kek, enc)
	return string(b), err
}
