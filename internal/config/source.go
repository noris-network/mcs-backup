package config

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/goccy/go-yaml"
)

// parseEnviron turns KEY=VALUE pairs into a map. Later entries win.
func parseEnviron(environ []string) map[string]string {
	env := make(map[string]string, len(environ))
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			env[k] = v
		}
	}
	return env
}

// Getenv returns a lookup of the variables in environ, completed by the YAML
// file that MCS_BACKUP_CONFIG names, as Load sees them: the CLI and the logger
// find the socket and the log settings there too. The file is read on first
// use; if it cannot be read, environ alone counts, and serve reports why.
func Getenv(environ []string) func(string) string {
	merged := sync.OnceValue(func() map[string]string {
		env := parseEnviron(environ)
		if path := env["MCS_BACKUP_CONFIG"]; path != "" {
			withFile := maps.Clone(env)
			if mergeFile(withFile, path) == nil {
				return withFile
			}
		}
		return env
	})
	return func(key string) string { return merged()[key] }
}

// mergeFile adds the settings from the YAML file at path to env. Keys are the
// environment variable names; variables that are already set (even to an empty
// value) win over the file. Scalars become strings, lists become shell-quoted
// argument strings (colon separated for the *_PATHS variables) and mappings
// become JSON.
func mergeFile(env map[string]string, path string) error {
	data, err := os.ReadFile(path) //nolint:gosec // the operator chooses the config file
	if err != nil {
		return err
	}
	var doc map[string]any
	dec := yaml.NewDecoder(strings.NewReader(string(data)), yaml.Strict())
	if err := dec.Decode(&doc); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("%s: %w", path, err)
	}
	for key, val := range doc {
		if _, set := env[key]; set {
			continue
		}
		s, err := yamlValue(key, val)
		if err != nil {
			return fmt.Errorf("%s: %s: %w", path, key, err)
		}
		env[key] = s
	}
	return nil
}

func yamlValue(key string, val any) (string, error) {
	switch v := val.(type) {
	case nil:
		return "", nil
	case string:
		return v, nil
	case bool:
		return strconv.FormatBool(v), nil
	case int64:
		return strconv.FormatInt(v, 10), nil
	case uint64:
		return strconv.FormatUint(v, 10), nil
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), nil
	case []any:
		items := make([]string, len(v))
		for i, item := range v {
			s, err := yamlValue(key, item)
			if err != nil {
				return "", err
			}
			items[i] = s
		}
		if strings.HasSuffix(key, "_PATHS") {
			return strings.Join(items, ":"), nil
		}
		return JoinArgs(items), nil
	case map[string]any:
		b, err := json.Marshal(v)
		if err != nil {
			return "", err
		}
		return string(b), nil
	default:
		return "", fmt.Errorf("unsupported value of type %T", val)
	}
}
