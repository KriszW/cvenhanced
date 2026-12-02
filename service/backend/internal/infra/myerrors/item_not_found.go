package myerrors

import (
	"fmt"
)

var ErrItemNotFoundError ItemNotFoundError = ItemNotFoundError{}

type ItemNotFoundError struct {
	CustomError
	Id string
}

func (e ItemNotFoundError) Error() string {
	return e.Message
}

func (e ItemNotFoundError) Unwrap() error {
	return e.CustomError.Unwrap()
}

func NewItemNotFound(id string) error {
	return ItemNotFoundError{
		CustomError{
			nil,
			fmt.Sprintf("item not found with id: %s", id),
			"",
		},
		id,
	}
}

func NewItemNotFoundWithMessage(id, message string) error {
	return ItemNotFoundError{
		CustomError{
			nil,
			message,
			"",
		},
		id,
	}
}
