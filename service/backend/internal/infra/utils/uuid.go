package utils

import "github.com/google/uuid"

func AddNewUuidGenerator() func() uuid.UUID {
	return func() uuid.UUID {
		uuid, err := uuid.NewV7()
		if err != nil {
			panic(err)
		}

		return uuid
	}
}
