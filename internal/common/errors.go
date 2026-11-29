package common

import "fmt"

// UserFacingError はユーザーにそのまま表示するエラー。
type UserFacingError struct {
	Message string
}

func (e *UserFacingError) Error() string { return e.Message }

// Errorf は書式付きで UserFacingError を作る。
func Errorf(format string, args ...any) *UserFacingError {
	return &UserFacingError{Message: fmt.Sprintf(format, args...)}
}
