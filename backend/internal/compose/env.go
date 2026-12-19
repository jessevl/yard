// @file env.go
// @description Reading and writing an app's .env, deciding which variables are secrets and which values are placeholders, and generating random secrets.
// Used by: analyze.go, single.go, internal/deploy (the .env file, sealed secrets).
package compose

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"regexp"
	"strings"

	"github.com/compose-spec/compose-go/v2/dotenv"
)

// secretName matches names that hold a password, key or token. It is meant to match what the container inspect masks
// (docs/api/apps.md), so a value Yard hides there is one it offers to generate here.
var secretName = regexp.MustCompile(`(?i)(KEY|SECRET|TOKEN|PASS|SALT)`)

// notSecretSuffix are names that point at a secret rather than hold one (DB_PASSWORD_FILE, SSH_KEY_PATH).
var notSecretSuffix = []string{"_FILE", "_PATH", "_DIR", "_URL", "_NAME", "_USER", "_USERNAME", "_ENABLED"}

// IsSecretName reports whether a variable's name says its value is a secret.
func IsSecretName(name string) bool {
	up := strings.ToUpper(name)
	for _, s := range notSecretSuffix {
		if strings.HasSuffix(up, s) {
			return false
		}
	}
	return secretName.MatchString(name)
}

var placeholderValues = map[string]bool{
	"": true, "changeme": true, "change_me": true, "change-me": true, "changeit": true, "password": true, "passw0rd": true,
	"secret": true, "postgres": true, "admin": true, "pass": true, "123456": true, "example": true, "todo": true,
	"xxx": true, "xxxx": true, "replace_me": true, "replaceme": true, "default": true, "test": true,
}

// IsPlaceholder reports whether a secret's value is empty or an obvious stand-in that should be replaced.
func IsPlaceholder(value string) bool {
	v := strings.ToLower(strings.TrimSpace(value))
	return placeholderValues[v] || strings.HasPrefix(v, "your_") || strings.HasPrefix(v, "your-") ||
		(strings.HasPrefix(v, "<") && strings.HasSuffix(v, ">"))
}

const secretAlphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

// GenerateSecret returns n random letters and digits from the system's random source. Letters and digits only, so the
// value is safe in a .env file, a URL and a database password without quoting.
func GenerateSecret(n int) (string, error) {
	limit := big.NewInt(int64(len(secretAlphabet)))
	b := make([]byte, n)
	for i := range b {
		v, err := rand.Int(rand.Reader, limit)
		if err != nil {
			return "", fmt.Errorf("generate secret: %w", err)
		}
		b[i] = secretAlphabet[v.Int64()]
	}
	return string(b), nil
}

// ParseEnv reads .env text into variables, in file order.
func ParseEnv(text string) ([]EnvVar, error) {
	m, err := dotenv.UnmarshalBytesWithLookup([]byte(text), nil)
	if err != nil {
		return nil, fmt.Errorf("read .env: %w", err)
	}
	// The parser returns a map; keep the file's order by reading names off the lines.
	var out []EnvVar
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "export "))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, _, ok := strings.Cut(line, "=")
		name = strings.TrimSpace(name)
		if v, found := m[name]; ok && found && !seen[name] {
			seen[name] = true
			out = append(out, EnvVar{Name: name, Value: v})
		}
	}
	return out, nil
}

var plainValue = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]*$`)

// FormatEnv writes variables as .env text, quoting values that need it.
func FormatEnv(vars []EnvVar) string {
	var b strings.Builder
	for _, v := range vars {
		b.WriteString(v.Name + "=" + quoteValue(v.Value) + "\n")
	}
	return b.String()
}

func quoteValue(v string) string {
	switch {
	case plainValue.MatchString(v):
		return v
	case !strings.ContainsAny(v, "'\n\r"):
		return "'" + v + "'"
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "$", `\$`)
	return `"` + r.Replace(v) + `"`
}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ValidEnvName reports whether name is a legal variable name.
func ValidEnvName(name string) bool { return envName.MatchString(name) }
