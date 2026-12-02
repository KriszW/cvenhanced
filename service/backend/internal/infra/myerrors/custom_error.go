// Package myerrors holds the base's typed errors.
package myerrors

// CustomError is an error with an optional cause, message and link.
type CustomError struct {
	Err     *error
	Message string
	Link    string
}

func (e CustomError) Error() string {
	if e.Err != nil {
		return (*e.Err).Error()
	}

	if e.Message != "" {
		return e.Message
	}

	return "unknown error"
}

// Unwrap returns the cause, or nil when the error was made without one.
func (e CustomError) Unwrap() error {
	if e.Err == nil {
		return nil
	}
	return *e.Err
}

// RecyclerError is the old name of CustomError.
//
// Deprecated: use CustomError.
type RecyclerError = CustomError
