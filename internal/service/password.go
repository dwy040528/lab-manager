package service

import (
	"errors"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

func ValidPassword(password string) bool {
	return utf8.RuneCountInString(password) >= 10 && len(password) <= 72 && strings.TrimSpace(password) != ""
}

func PasswordHash(password string) (string, error) {
	if !ValidPassword(password) {
		return "", errors.New("密码至少 10 个字符且不得超过 72 字节")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}
