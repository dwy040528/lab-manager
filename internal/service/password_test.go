package service

import "testing"

func TestValidPasswordMinimumLength(t *testing.T) {
	for _, password := range []string{"123456", "密码六个字符"} {
		if !ValidPassword(password) {
			t.Error("expected a six-character password to pass")
		}
	}
	for _, password := range []string{"12345", "密码五字符"} {
		if ValidPassword(password) {
			t.Error("expected a five-character password to fail")
		}
	}
}
