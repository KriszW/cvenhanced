package configuration

import (
	"fmt"
	"strings"
)

// SecretSpec binds one config field to the environment variable that supplies it.
// Secrets are never read from YAML: the target is always overwritten from the environment.
type SecretSpec struct {
	Env      string
	Target   *string
	Required bool
}

// LookupFunc matches os.LookupEnv so tests can inject an environment.
type LookupFunc func(key string) (string, bool)

// LoadSecrets fills every target from its environment variable. Errors name the missing
// variables but never include values.
func LoadSecrets(specs []SecretSpec, lookup LookupFunc) error {
	var missing []string

	for _, spec := range specs {
		value, _ := lookup(spec.Env)
		value = strings.TrimSpace(unescapeNewlines(value))

		if value == "" && spec.Required {
			missing = append(missing, spec.Env)
		}

		*spec.Target = value
	}

	if len(missing) > 0 {
		return fmt.Errorf("missing required secrets: %s", strings.Join(missing, ", "))
	}

	return nil
}

// unescapeNewlines allows multi-line values such as PEM keys to be stored on one dotenv line.
func unescapeNewlines(value string) string {
	return strings.ReplaceAll(value, `\n`, "\n")
}
