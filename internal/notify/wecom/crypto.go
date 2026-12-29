package wecom

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"sort"
	"strings"
)

// SignWeCom 按企业微信文档计算回调签名：把 token/timestamp/nonce/encrypt 排序后拼接，再做 SHA1。
func SignWeCom(token, timestamp, nonce, encrypt string) string {
	parts := []string{token, timestamp, nonce, encrypt}
	sort.Strings(parts)
	sum := sha1.Sum([]byte(strings.Join(parts, "")))
	return hex.EncodeToString(sum[:])
}

// EncryptWeCom 按企业微信规范加密：16 字节随机数 + 4 字节长度 + 明文 + corpID，再 PKCS7 填充后 AES-CBC。
func EncryptWeCom(encodingAESKey, corpID, plain string) (string, error) {
	key, err := decodeAESKey(encodingAESKey)
	if err != nil {
		return "", err
	}
	random := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, random); err != nil {
		return "", err
	}
	msg := []byte(plain)
	buf := make([]byte, 0, 16+4+len(msg)+len(corpID))
	buf = append(buf, random...)
	lenBuf := make([]byte, 4)
	binary.BigEndian.PutUint32(lenBuf, uint32(len(msg)))
	buf = append(buf, lenBuf...)
	buf = append(buf, msg...)
	buf = append(buf, []byte(corpID)...)
	padded := pkcs7Pad(buf, 32)
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	iv := key[:16]
	out := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, padded)
	return base64.StdEncoding.EncodeToString(out), nil
}

// DecryptWeCom 解密回调密文，并核对 corpID，防止把别的企业的消息误解析成本系统事件。
func DecryptWeCom(encodingAESKey, corpID, encrypt string) (string, error) {
	key, err := decodeAESKey(encodingAESKey)
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(encrypt)
	if err != nil {
		return "", err
	}
	if len(raw) == 0 || len(raw)%aes.BlockSize != 0 {
		return "", fmt.Errorf("invalid wecom ciphertext")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	plain := make([]byte, len(raw))
	cipher.NewCBCDecrypter(block, key[:16]).CryptBlocks(plain, raw)
	plain, err = pkcs7Unpad(plain, 32)
	if err != nil {
		return "", err
	}
	if len(plain) < 20 {
		return "", fmt.Errorf("invalid wecom payload")
	}
	msgLen := binary.BigEndian.Uint32(plain[16:20])
	if int(msgLen) < 0 || 20+int(msgLen) > len(plain) {
		return "", fmt.Errorf("invalid wecom message length")
	}
	msg := string(plain[20 : 20+msgLen])
	gotCorp := string(plain[20+msgLen:])
	if corpID != "" && gotCorp != corpID {
		return "", fmt.Errorf("wecom corp id mismatch")
	}
	return msg, nil
}

// decodeAESKey 把企业微信 EncodingAESKey 补上等号后 Base64 解码，必须得到 32 字节 AES-256 密钥。
func decodeAESKey(encodingAESKey string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(encodingAESKey + "=")
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("encoding aes key must decode to 32 bytes")
	}
	return key, nil
}

// pkcs7Pad 按企业微信要求用 32 字节块做 PKCS7 填充。
func pkcs7Pad(data []byte, block int) []byte {
	n := block - len(data)%block
	if n == 0 {
		n = block
	}
	out := make([]byte, len(data)+n)
	copy(out, data)
	for i := len(data); i < len(out); i++ {
		out[i] = byte(n)
	}
	return out
}

// pkcs7Unpad 去掉 PKCS7 填充，并检查每个填充字节是否一致。
func pkcs7Unpad(data []byte, block int) ([]byte, error) {
	if len(data) == 0 || len(data)%block != 0 {
		return nil, fmt.Errorf("invalid padding")
	}
	n := int(data[len(data)-1])
	if n == 0 || n > block || n > len(data) {
		return nil, fmt.Errorf("invalid padding")
	}
	for i := 0; i < n; i++ {
		if data[len(data)-1-i] != byte(n) {
			return nil, fmt.Errorf("invalid padding")
		}
	}
	return data[:len(data)-n], nil
}
