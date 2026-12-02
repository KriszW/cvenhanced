package configuration

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

var testKeys = []string{"MY_A", "MY_B"}

func fakeFiles(files map[string]string) func(string) ([]byte, error) {
	return func(path string) ([]byte, error) {
		content, ok := files[filepath.ToSlash(path)]
		if !ok {
			return nil, fs.ErrNotExist
		}
		return []byte(content), nil
	}
}

func TestResolveSecretSourceEnvProvider(t *testing.T) {
	lookup, source, err := ResolveSecretSource(context.Background(), testKeys, SourceOptions{
		Env: envOf(map[string]string{EnvSecretsProvider: "env", "MY_A": "from-env"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if source.Provider != ProviderEnv {
		t.Errorf("provider = %q", source.Provider)
	}
	if v, _ := lookup("MY_A"); v != "from-env" {
		t.Errorf("MY_A = %q", v)
	}
}

func TestResolveSecretSourceDefaultsToFilesInDefaultDir(t *testing.T) {
	lookup, source, err := ResolveSecretSource(context.Background(), testKeys, SourceOptions{
		Env:        envOf(nil),
		DefaultDir: "home/.myservice-secrets/development",
		ReadFile:   fakeFiles(map[string]string{"home/.myservice-secrets/development/MY_A": "a-value\n"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if source.Provider != ProviderFiles {
		t.Errorf("provider = %q", source.Provider)
	}
	if v, ok := lookup("MY_A"); !ok || v != "a-value\n" {
		t.Errorf("MY_A = %q, %v", v, ok)
	}
	if _, ok := lookup("MY_B"); ok {
		t.Error("missing file should mean the key is not set")
	}
}

func TestResolveSecretSourceFilesUsesConfiguredDir(t *testing.T) {
	lookup, _, err := ResolveSecretSource(context.Background(), testKeys, SourceOptions{
		Env:        envOf(map[string]string{EnvSecretsProvider: "FILES", EnvSecretsDir: "custom"}),
		DefaultDir: "unused",
		ReadFile:   fakeFiles(map[string]string{"custom/MY_B": "b"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := lookup("MY_B"); v != "b" {
		t.Errorf("MY_B = %q", v)
	}
}

func TestEmptyPlaceholderFileCountsAsMissing(t *testing.T) {
	lookup, _, err := ResolveSecretSource(context.Background(), testKeys, SourceOptions{
		Env:        envOf(nil),
		DefaultDir: "dir",
		ReadFile:   fakeFiles(map[string]string{"dir/MY_A": "", "dir/MY_B": "b"}),
	})
	if err != nil {
		t.Fatal(err)
	}

	var a, b string
	err = LoadSecrets([]SecretSpec{
		{Env: "MY_A", Target: &a, Required: true},
		{Env: "MY_B", Target: &b, Required: true},
	}, lookup)
	if err == nil || err.Error() != "missing required secrets: MY_A" {
		t.Fatalf("got %v", err)
	}
}

func TestResolveSecretSourceFilesFailsWhenFolderIsEmpty(t *testing.T) {
	_, _, err := ResolveSecretSource(context.Background(), testKeys, SourceOptions{
		Env:        envOf(nil),
		DefaultDir: "empty",
		ReadFile:   fakeFiles(nil),
	})
	if err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("expected error naming the folder, got %v", err)
	}
}

func TestResolveSecretSourceFilesReportsUnreadableFile(t *testing.T) {
	_, _, err := ResolveSecretSource(context.Background(), testKeys, SourceOptions{
		Env:      envOf(map[string]string{EnvSecretsDir: "dir"}),
		ReadFile: func(string) ([]byte, error) { return nil, errors.New("access denied") },
	})
	if err == nil || !strings.Contains(err.Error(), "MY_A") {
		t.Fatalf("expected error naming the key, got %v", err)
	}
}

func TestResolveSecretSourceRejectsUnknownProvider(t *testing.T) {
	_, _, err := ResolveSecretSource(context.Background(), testKeys, SourceOptions{
		Env: envOf(map[string]string{EnvSecretsProvider: "vault"}),
	})
	if err == nil || !strings.Contains(err.Error(), "vault") {
		t.Fatalf("got %v", err)
	}
}
