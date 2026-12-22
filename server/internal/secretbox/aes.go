package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"strings"
)

// EncryptAESGCM encrypts plaintext with AES-256-GCM using a 32-byte key derived via SHA-256 from masterSecret.
// Output format: "v1:" + base64(nonce || ciphertext).
func EncryptAESGCM(masterSecret, plaintext string) (string, error) {
	if strings.TrimSpace(plaintext) == "" {
		return "", errors.New("明文凭据不能为空")
	}
	key := deriveKey(masterSecret)
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return "v1:" + base64.StdEncoding.EncodeToString(sealed), nil
}

// DecryptAESGCM decrypts a "v1:<b64>" ciphertext back to plaintext.
func DecryptAESGCM(masterSecret, encoded string) (string, error) {
	encoded = strings.TrimSpace(encoded)
	if encoded == "" {
		return "", errors.New("密文为空")
	}
	if !strings.HasPrefix(encoded, "v1:") {
		return "", errors.New("未知的密文版本格式")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(encoded, "v1:"))
	if err != nil {
		return "", err
	}
	key := deriveKey(masterSecret)
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	ns := gcm.NonceSize()
	if len(raw) < ns+gcm.Overhead() {
		return "", errors.New("密文数据损坏或长度不足")
	}
	plain, err := gcm.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return "", errors.New("解密凭据失败（密钥不匹配或密文损坏）")
	}
	return string(plain), nil
}

// MaskSecret returns a safe masked preview without leaking full secret material.
func MaskSecret(authType, plaintext string) string {
	s := strings.TrimSpace(plaintext)
	if s == "" {
		return ""
	}
	if authType == "ssh_key" {
		firstLine := strings.Split(s, "\n")[0]
		if len(firstLine) > 28 {
			firstLine = firstLine[:28]
		}
		return firstLine + "... (SSH 私钥已加密)"
	}
	if len(s) <= 8 {
		return "****"
	}
	return s[:4] + "****" + s[len(s)-4:]
}

func deriveKey(masterSecret string) [32]byte {
	s := strings.TrimSpace(masterSecret)
	if s == "" {
		s = "ai-dev-platform-default-secretbox-key"
	}
	return sha256.Sum256([]byte("aidev-git-cred-v1:" + s))
}
