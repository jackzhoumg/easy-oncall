package auth

import "golang.org/x/crypto/bcrypt"

// bcryptCost 是 bcrypt 的计算成本。数字越大越慢，越能抵抗暴力破解。12 是常见的生产取值。
const bcryptCost = 12

// HashPassword 用 bcrypt 把明文密码变成不可逆哈希。
// bcrypt 会自动加盐，同一密码每次哈希结果都不同，适合存用户密码。
func HashPassword(plain string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(plain), bcryptCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

// CheckPassword 比较哈希与明文。比较失败返回 false，不区分“密码错”和“哈希损坏”，避免把内部细节暴露给调用方。
func CheckPassword(hash, plain string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}
