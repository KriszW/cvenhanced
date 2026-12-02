package configuration

import (
	"strings"
	"testing"
)

func envOf(values map[string]string) LookupFunc {
	return func(key string) (string, bool) {
		v, ok := values[key]
		return v, ok
	}
}

func TestLoadSecrets(t *testing.T) {
	tests := []struct {
		name        string
		env         map[string]string
		required    bool
		yamlValue   string
		want        string
		wantErrVars []string
	}{
		{name: "reads value from env", env: map[string]string{"MY_X": "abc"}, required: true, want: "abc"},
		{name: "env overrides yaml", env: map[string]string{"MY_X": "fromenv"}, yamlValue: "fromyaml", want: "fromenv"},
		{name: "yaml value is ignored when env is unset", yamlValue: "fromyaml", want: ""},
		{name: "trims surrounding whitespace", env: map[string]string{"MY_X": "  abc \n"}, want: "abc"},
		{name: "unescapes newlines", env: map[string]string{"MY_X": `line1\nline2`}, want: "line1\nline2"},
		{name: "missing required fails", required: true, wantErrVars: []string{"MY_X"}},
		{name: "blank required fails", env: map[string]string{"MY_X": "   "}, required: true, wantErrVars: []string{"MY_X"}},
		{name: "missing optional is fine", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target := tt.yamlValue
			err := LoadSecrets([]SecretSpec{{Env: "MY_X", Target: &target, Required: tt.required}}, envOf(tt.env))

			if len(tt.wantErrVars) > 0 {
				if err == nil {
					t.Fatalf("expected error naming %v, got nil", tt.wantErrVars)
				}
				for _, v := range tt.wantErrVars {
					if !strings.Contains(err.Error(), v) {
						t.Errorf("error %q does not name %s", err, v)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if target != tt.want {
				t.Errorf("target = %q, want %q", target, tt.want)
			}
		})
	}
}

func TestLoadSecretsReportsAllMissingVariables(t *testing.T) {
	var a, b, c string
	err := LoadSecrets([]SecretSpec{
		{Env: "MY_A", Target: &a, Required: true},
		{Env: "MY_B", Target: &b, Required: true},
		{Env: "MY_C", Target: &c},
	}, envOf(nil))

	if err == nil || err.Error() != "missing required secrets: MY_A, MY_B" {
		t.Fatalf("got %v", err)
	}
}

func TestLoadSecretsNeverLeaksValues(t *testing.T) {
	var present, missing string
	err := LoadSecrets([]SecretSpec{
		{Env: "MY_PRESENT", Target: &present, Required: true},
		{Env: "MY_MISSING", Target: &missing, Required: true},
	}, envOf(map[string]string{"MY_PRESENT": "super-secret-value"}))

	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "super-secret-value") {
		t.Fatalf("error leaks a secret value: %v", err)
	}
}
