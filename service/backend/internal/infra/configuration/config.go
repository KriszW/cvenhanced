package configuration

import "github.com/KriszW/cvenhanced/service/backend/internal/infra/configuration/internal"

type Config struct {
	Manifest Manifest
}

func SetupConfig[T any]() T {
	internal.SetupViper()

	return internal.CreateConfigWithViper[T]()
}
