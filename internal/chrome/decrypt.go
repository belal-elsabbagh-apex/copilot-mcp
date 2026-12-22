package chrome

// Chrome's macOS cookie encryption ("v10"): AES-128-CBC under a PBKDF2 key from the Keychain
// password, IV of 16 spaces, PKCS7 padding. Since cookie database version 24 the plaintext starts
// with SHA-256(host_key).

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1" //nolint:gosec // Chrome's fixed key derivation
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/shared"
)

const (
	encryptionPrefix = "v10"
	keySalt          = "saltysalt"
	keyIterations    = 1003
	keyLength        = 16
	hostHashVersion  = 24
)

func deriveKey(password Password) ([]byte, error) {
	// Background: the result is cached for the process, so one caller's cancellation must not
	// become everyone's "denied".
	secret, err := password(context.Background())
	if err != nil {
		return nil, shared.Expectedf("Keychain access denied: could not read \"Chrome Safe Storage\" (%v). Allow the Keychain prompt, then restart this process", err)
	}
	return pbkdf2.Key(sha1.New, secret, []byte(keySalt), keyIterations, keyLength)
}

// value is row's cookie value in plain text.
func (r *Reader) value(row cookieRow) (string, error) {
	if row.Encrypted == "" {
		return row.Value, nil
	}
	encrypted, err := hex.DecodeString(row.Encrypted)
	if err != nil {
		return "", fmt.Errorf("cookie for %s is not hex: %w", row.Host, err)
	}
	ciphertext, ok := bytes.CutPrefix(encrypted, []byte(encryptionPrefix))
	if !ok {
		return "", fmt.Errorf("cookie for %s has unsupported encryption prefix %q (only %s is supported)", row.Host, encrypted[:min(len(encryptionPrefix), len(encrypted))], encryptionPrefix)
	}
	if len(ciphertext) == 0 || len(ciphertext)%aes.BlockSize != 0 {
		return "", fmt.Errorf("cookie for %s is truncated", row.Host)
	}
	key, err := r.key()
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	plain := make([]byte, len(ciphertext))
	cipher.NewCBCDecrypter(block, bytes.Repeat([]byte{' '}, aes.BlockSize)).CryptBlocks(plain, ciphertext)
	padding := int(plain[len(plain)-1])
	if padding == 0 || padding > aes.BlockSize || !bytes.HasSuffix(plain, bytes.Repeat([]byte{byte(padding)}, padding)) {
		return "", fmt.Errorf("cookie for %s did not decrypt (bad padding)", row.Host)
	}
	plain = plain[:len(plain)-padding]
	if row.Version >= hostHashVersion {
		hash := sha256.Sum256([]byte(row.Host))
		rest, ok := bytes.CutPrefix(plain, hash[:])
		if !ok {
			return "", fmt.Errorf("cookie for %s did not decrypt (host hash mismatch)", row.Host)
		}
		plain = rest
	}
	return string(plain), nil
}
