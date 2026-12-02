package myerrors

var ErrUserNotLoggedIn UserNotLoggedInError = UserNotLoggedInError{}

type UserNotLoggedInError struct {
	CustomError
}

func (e UserNotLoggedInError) Error() string {
	return e.Message
}

func (e UserNotLoggedInError) Unwrap() error {
	return e.CustomError.Unwrap()
}

func NewUserNotLoggedIn() error {
	return UserNotLoggedInError{
		CustomError{
			nil,
			"user not logged in",
			"",
		},
	}
}

func NewUserNotLoggedInWithMessage(message string) error {
	return UserNotLoggedInError{
		CustomError{
			nil,
			message,
			"",
		},
	}
}
