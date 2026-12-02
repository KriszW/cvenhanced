package configuration

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Secret providers, selected with SECRETS_PROVIDER.
const (
	ProviderFiles = "files"
	ProviderEnv   = "env"

	EnvSecretsProvider = "SECRETS_PROVIDER"
	EnvSecretsDir      = "SECRETS_DIR"
)

// SourceOptions holds what a secret source needs from the outside world, injectable for tests.
type SourceOptions struct {
	// Env reads process environment variables (os.LookupEnv in production).
	Env LookupFunc
	// ReadFile reads a file (os.ReadFile in production).
	ReadFile func(path string) ([]byte, error)
	// DefaultDir is the files provider folder when SECRETS_DIR is unset.
	DefaultDir string
}

// Source describes where secrets came from, for logging. It holds no values.
type Source struct {
	Provider string
}

// ResolveSecretSource builds the lookup for the configured provider, loading the given keys.
// It returns the source for logging.
func ResolveSecretSource(_ context.Context, keys []string, opts SourceOptions) (LookupFunc, Source, error) {
	provider, _ := opts.Env(EnvSecretsProvider)
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "" {
		provider = ProviderFiles
	}
	source := Source{Provider: provider}

	switch provider {
	case ProviderEnv:
		return opts.Env, source, nil

	case ProviderFiles:
		dir, _ := opts.Env(EnvSecretsDir)
		if strings.TrimSpace(dir) == "" {
			dir = opts.DefaultDir
		}
		values, err := loadSecretFiles(dir, keys, opts.ReadFile)
		if err != nil {
			return nil, source, err
		}
		return mapLookup(values), source, nil

	default:
		return nil, source, fmt.Errorf("unknown %s %q (use %s or %s)",
			EnvSecretsProvider, provider, ProviderFiles, ProviderEnv)
	}
}

// loadSecretFiles reads one file per key from dir; a missing file means the key is not set.
func loadSecretFiles(dir string, keys []string, readFile func(string) ([]byte, error)) (map[string]string, error) {
	if dir == "" {
		return nil, fmt.Errorf("no secrets folder configured; set %s", EnvSecretsDir)
	}

	values := make(map[string]string, len(keys))
	found := 0
	for _, key := range keys {
		content, err := readFile(filepath.Join(dir, key))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read secret file for %s: %w", key, err)
		}
		values[key] = string(content)
		found++
	}

	if found == 0 {
		return nil, fmt.Errorf("no secret files found in %s (expected files named like %s)", dir, keys[0])
	}
	return values, nil
}

func mapLookup(values map[string]string) LookupFunc {
	return func(key string) (string, bool) {
		v, ok := values[key]
		return v, ok
	}
}

// DefaultSecretsDir is ~/.<service>-secrets/<environment>, outside the repository.
func DefaultSecretsDir(service, environment string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "."+strings.ToLower(service)+"-secrets", strings.ToLower(environment))
}
