package internal

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/fsnotify/fsnotify"
	"github.com/spf13/viper"
)

func SetupViper() {
	viper.SetConfigName("configs")
	viper.SetConfigName("config")
	viper.SetConfigType("yml")
	viper.AddConfigPath("/app/config")
	viper.AddConfigPath("../../configs")
	viper.AddConfigPath("../config")
	viper.AddConfigPath("../../config")
	viper.AddConfigPath(".")

	if err := viper.ReadInConfig(); err != nil {
		var notFound viper.ConfigFileNotFoundError
		if errors.As(err, &notFound) {
			panic(fmt.Errorf("config file was not found"))
		}
		panic(fmt.Errorf("unknown error while reading config file %w", err))
	}

	env, valueFound := os.LookupEnv("SERVICE_ENV")
	if !valueFound {
		env = "Development"
	}

	viper.SetConfigName(fmt.Sprintf("config.%s", strings.ToLower(env)))

	if err := viper.MergeInConfig(); err != nil {
		var notFound viper.ConfigFileNotFoundError
		if errors.As(err, &notFound) {
			panic(fmt.Errorf("env: '%s' config file was not found", env))
		}
		panic(fmt.Errorf("unknown error while reading '%s' env config file %w", env, err))
	}

	viper.SetEnvPrefix("SERVICE")
	viper.AutomaticEnv()

	viper.OnConfigChange(func(e fsnotify.Event) {
		fmt.Println("Config file changed:", e.Name)
	})
	viper.WatchConfig()
}

func CreateConfigWithViper[T any]() T {
	var output T

	err := viper.Unmarshal(&output)
	if err != nil {
		panic(fmt.Errorf("failed to deserialize the config after reading the config files"))
	}

	return output
}
