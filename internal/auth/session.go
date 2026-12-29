package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
)

// NewToken 生成会话令牌或集成密钥。
// 明文只在创建时返回给客户端；数据库只存 SHA-256 哈希。
// 这样即使数据库泄露，攻击者也拿不到可直接使用的 cookie / webhook key。
func NewToken() (plain string, hash string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	plain = hex.EncodeToString(buf)
	return plain, HashToken(plain), nil
}

// HashToken 对明文令牌做 SHA-256。会话校验时先哈希再查库，与密码哈希的思路类似，但会话令牌本身已是高熵随机数，不必再用 bcrypt。
func HashToken(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}
