package signal

// FieldError identifies the input an administrator can correct.
type FieldError struct {
	// Field identifies the invalid HTML form input.
	Field string
	// Message explains how to correct the invalid field.
	Message string
}

// Error returns the validation message for display to an administrator.
func (e *FieldError) Error() string { return e.Message }

// Unwrap exposes ErrInvalid for typed validation errors.
func (e *FieldError) Unwrap() error { return ErrInvalid }

// InvalidField builds a field-specific validation error.
func InvalidField(field, message string) error { return &FieldError{Field: field, Message: message} }
