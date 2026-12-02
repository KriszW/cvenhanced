package myerrors

import (
	"errors"
	"testing"
)

func TestUnwrapWithoutCause(t *testing.T) {
	for _, err := range []error{NewItemNotFound("42"), NewUserNotLoggedIn(), CustomError{Message: "x"}} {
		if got := errors.Unwrap(err); got != nil {
			t.Errorf("Unwrap(%T) = %v, want nil", err, got)
		}
		if !errors.As(err, new(CustomError)) && !errors.As(err, new(ItemNotFoundError)) && !errors.As(err, new(UserNotLoggedInError)) {
			t.Errorf("errors.As failed for %T", err)
		}
	}
}

func TestUnwrapWithCause(t *testing.T) {
	cause := errors.New("cause")
	err := ItemNotFoundError{CustomError: CustomError{Err: &cause}}
	if !errors.Is(err, cause) {
		t.Error("cause not reachable through Unwrap")
	}
}
