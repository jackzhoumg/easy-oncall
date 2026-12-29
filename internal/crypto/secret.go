package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"fmt"
	"io"
)

// Encrypt 用 AES-GCM 加密渠道密钥等敏感配置。
// AES-GCM 同时提供机密性和完整性：密文被篡改时 Decrypt 会失败。
// 返回值里的 ciphertext 把随机 nonce 拼在密文前面，解密时再拆开。
// suffix 只保留明文末 4 位，方便 UI 展示“密钥后四位”，而不回传完整密钥。
func Encrypt(key []byte, plaintext string) ([]byte, string, error) {
	if len(key) != 32 {
		return nil, "", fmt.Errorf("master key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, "", err
	}
	// GCM 要求每次加密使用不同 nonce，否则会泄露明文关系。这里用密码学安全随机数。
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, "", err
	}
	ciphertext := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return ciphertext, Suffix(plaintext), nil
}

// Decrypt 解开 Encrypt 产出的密文。先校验主密钥长度，再拆 nonce，最后用 GCM Open 验证并解密。
func Decrypt(key []byte, ciphertext []byte) (string, error) {
	if len(key) != 32 {
		return "", fmt.Errorf("master key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(ciphertext) < gcm.NonceSize() {
		return "", fmt.Errorf("ciphertext too short")
	}
	nonce, data := ciphertext[:gcm.NonceSize()], ciphertext[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, data, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// Suffix 返回明文最后 4 个字符，供列表接口展示，避免把完整 webhook / secret 回给前端。
func Suffix(plaintext string) string {
	if len(plaintext) <= 4 {
		return plaintext
	}
	return plaintext[len(plaintext)-4:]
}
