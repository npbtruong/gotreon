package domain

import "errors"

// Sentinel errors. The HTTP layer maps them to status codes, so services never
// need to know about HTTP.
var (
	ErrNotFound     = errors.New("Không tìm thấy nội dung bạn yêu cầu")
	ErrUnauthorized = errors.New("Bạn cần đăng nhập để tiếp tục")
	ErrForbidden    = errors.New("Bạn không có quyền thực hiện thao tác này")
	ErrConflict     = errors.New("Dữ liệu đã thay đổi, vui lòng thử lại")
	ErrRateLimited  = errors.New("Bạn thao tác quá nhanh, vui lòng thử lại sau ít phút")
)

// ValidationError is a business-rule violation that is safe to show to the user.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// Invalid builds a ValidationError without a specific field.
func Invalid(msg string) error { return &ValidationError{Message: msg} }

// InvalidField builds a ValidationError attached to a form field.
func InvalidField(field, msg string) error { return &ValidationError{Field: field, Message: msg} }
