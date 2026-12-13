// Package openapi provides a fluent OpenAPI 3.1.0 specification builder,
// JSON Schema 2020-12 helpers, and a zero-build interactive Scalar API Reference
// HTML renderer with light/dark/system theming and localStorage auth persistence.
package openapi

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"

	"go.laravel.com/config"
)

const (
	DefaultDocsPath      = "/api/docs"
	DefaultSpecPath      = "/api/openapi.json"
	DefaultSubtitle      = "REST API Reference"
	DefaultScalarCDNURL  = "https://cdn.jsdelivr.net/npm/@scalar/api-reference"
	DefaultTheme         = ThemeSystem
	DefaultAPIKeyHeader  = "x-api-key"
	DefaultStoragePrefix = "laravel-openapi"
)

var (
	ErrInvalidVersion        = errors.New("openapi: invalid OpenAPI version (expected 3.1.x)")
	ErrEmptyTitle            = errors.New("openapi: spec info.title must not be empty")
	ErrEmptyVersion          = errors.New("openapi: spec info.version must not be empty")
	ErrInvalidPath           = errors.New("openapi: invalid path key")
	ErrEmptySecurityScheme   = errors.New("openapi: security scheme name must not be empty")
	ErrInvalidSecurityScheme = errors.New("openapi: invalid security scheme")
	ErrEmptySchemaName       = errors.New("openapi: component schema name must not be empty")
	ErrEmptyServerURL        = errors.New("openapi: server URL must not be empty")
	ErrInvalidConfig         = errors.New("openapi: invalid configuration")
)

// Theme configures the default color scheme of the interactive Scalar docs UI.
type Theme string

const (
	ThemeSystem Theme = "system"
	ThemeLight  Theme = "light"
	ThemeDark   Theme = "dark"
)

// ParseTheme parses "light", "dark", or "system" case-insensitively, defaulting to ThemeSystem.
func ParseTheme(raw string) Theme {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "light":
		return ThemeLight
	case "dark":
		return ThemeDark
	default:
		return ThemeSystem
	}
}

// Config holds settings for the openapi package.
type Config struct {
	// Enabled controls whether /api/docs and /api/openapi.json respond (404 when false).
	// Read from OPENAPI_ENABLED (default true).
	Enabled bool

	// DocsPath is the HTTP path serving the Scalar UI HTML page (default "/api/docs").
	// Read from OPENAPI_DOCS_PATH.
	DocsPath string

	// SpecPath is the HTTP path serving the OpenAPI 3.1 JSON document (default "/api/openapi.json").
	// Read from OPENAPI_SPEC_PATH.
	SpecPath string

	// Title overrides the page/toolbar title (falls back to spec.Info.Title -> APP_NAME -> "API Reference").
	// Read from OPENAPI_TITLE.
	Title string

	// Subtitle is displayed beneath the title in the toolbar (default "REST API Reference").
	// Read from OPENAPI_SUBTITLE.
	Subtitle string

	// ScalarCDNURL is the Scalar script URL (https://... or clean root-relative /vendor/scalar.js).
	// Read from OPENAPI_SCALAR_CDN_URL.
	ScalarCDNURL string

	// ScalarIntegrity optionally sets a Subresource Integrity (SRI) hash (e.g. "sha384-...")
	// on the Scalar <script> tag along with crossorigin="anonymous".
	// Read from OPENAPI_SCALAR_INTEGRITY.
	ScalarIntegrity string

	// DefaultTheme sets the initial theme when no localStorage preference is saved ("system", "light", "dark").
	// Read from OPENAPI_DEFAULT_THEME.
	DefaultTheme Theme

	// APIKeyHeader is the header injected from saved localStorage API key credentials (default "x-api-key").
	// Read from OPENAPI_API_KEY_HEADER.
	APIKeyHeader string

	// StoragePrefix namespaces localStorage keys for theme, API key, and Bearer token.
	// Read from OPENAPI_STORAGE_PREFIX.
	StoragePrefix string

	// AllowInlineSpec embeds the OpenAPI JSON directly in the Scalar page config when true.
	// Read from OPENAPI_ALLOW_INLINE_SPEC (default false).
	AllowInlineSpec bool

	// Spec optionally supplies the initial OpenAPI 3.1 specification.
	Spec *Spec
}

// DefaultConfig returns a Config initialized with standard defaults.
func DefaultConfig() Config {
	return Config{
		Enabled:       true,
		DocsPath:      DefaultDocsPath,
		SpecPath:      DefaultSpecPath,
		Subtitle:      DefaultSubtitle,
		ScalarCDNURL:  DefaultScalarCDNURL,
		DefaultTheme:  DefaultTheme,
		APIKeyHeader:  DefaultAPIKeyHeader,
		StoragePrefix: DefaultStoragePrefix,
	}
}

func configFromEnv(env *config.Env) Config {
	cfg := DefaultConfig()
	if env == nil {
		return cfg
	}

	cfg.Enabled = env.Bool("OPENAPI_ENABLED", true)
	cfg.DocsPath = env.String("OPENAPI_DOCS_PATH", DefaultDocsPath)
	cfg.SpecPath = env.String("OPENAPI_SPEC_PATH", DefaultSpecPath)
	cfg.Title = env.String("OPENAPI_TITLE", "")
	cfg.Subtitle = env.String("OPENAPI_SUBTITLE", DefaultSubtitle)
	cfg.ScalarCDNURL = env.String("OPENAPI_SCALAR_CDN_URL", DefaultScalarCDNURL)
	cfg.ScalarIntegrity = env.String("OPENAPI_SCALAR_INTEGRITY", "")
	cfg.DefaultTheme = ParseTheme(env.String("OPENAPI_DEFAULT_THEME", string(DefaultTheme)))
	cfg.APIKeyHeader = env.String("OPENAPI_API_KEY_HEADER", DefaultAPIKeyHeader)
	cfg.StoragePrefix = env.String("OPENAPI_STORAGE_PREFIX", DefaultStoragePrefix)
	cfg.AllowInlineSpec = env.Bool("OPENAPI_ALLOW_INLINE_SPEC", false)
	return cfg
}

// Validate checks security-sensitive configuration fields.
func (c Config) Validate() error {
	docsPath, err := ValidateRoutePath(c.DocsPath, "OPENAPI_DOCS_PATH")
	if err != nil {
		return err
	}
	specPath, err := ValidateRoutePath(c.SpecPath, "OPENAPI_SPEC_PATH")
	if err != nil {
		return err
	}
	if docsPath == specPath {
		return fmt.Errorf("%w: docs and spec paths must be distinct", ErrInvalidConfig)
	}
	if _, err := ValidateScalarScriptURL(c.ScalarCDNURL); err != nil {
		return err
	}
	if _, err := ValidateHeaderName(c.APIKeyHeader); err != nil {
		return err
	}
	if _, err := ValidateIntegrity(c.ScalarIntegrity); err != nil {
		return err
	}
	return nil
}

// ValidateIntegrity validates an optional Subresource Integrity (SRI) attribute value
// (empty or space-separated sha256-/sha384-/sha512- base64 digests).
func ValidateIntegrity(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	tokens := strings.Fields(trimmed)
	for _, tok := range tokens {
		algo, digest, ok := strings.Cut(tok, "-")
		if !ok || digest == "" {
			return "", fmt.Errorf("%w: invalid OPENAPI_SCALAR_INTEGRITY", ErrInvalidConfig)
		}
		switch algo {
		case "sha256", "sha384", "sha512":
		default:
			return "", fmt.Errorf("%w: unsupported OPENAPI_SCALAR_INTEGRITY algorithm %q", ErrInvalidConfig, algo)
		}
		for i := 0; i < len(digest); i++ {
			b := digest[i]
			isB64 := (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '+' || b == '/' || b == '='
			if !isB64 {
				return "", fmt.Errorf("%w: invalid OPENAPI_SCALAR_INTEGRITY digest characters", ErrInvalidConfig)
			}
		}
	}
	return strings.Join(tokens, " "), nil
}

// ResolveTitle picks the first non-empty title in priority order:
// Config.Title -> specTitle -> appName -> "API Reference".
func (c Config) ResolveTitle(specTitle, appName string) string {
	for _, candidate := range []string{c.Title, specTitle, appName} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return trimmed
		}
	}
	return "API Reference"
}

// ValidateRoutePath checks that raw is a clean root-relative path like "/api/docs".
func ValidateRoutePath(raw, fieldName string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if !strings.HasPrefix(trimmed, "/") ||
		len(trimmed) < 2 ||
		strings.HasPrefix(trimmed, "//") ||
		strings.Contains(trimmed, "//") ||
		strings.Contains(trimmed, "..") ||
		strings.Contains(trimmed, "\\") ||
		strings.ContainsAny(trimmed, "?#") ||
		path.Clean(trimmed) != trimmed {
		return "", fmt.Errorf("%w: invalid %s %q; must be a clean root-relative path", ErrInvalidConfig, fieldName, trimmed)
	}
	for i := 0; i < len(trimmed); i++ {
		b := trimmed[i]
		if b <= 0x20 || b >= 0x7f || b == '<' || b == '>' || b == '"' || b == '\'' || b == '`' {
			return "", fmt.Errorf("%w: invalid %s %q; contains forbidden characters", ErrInvalidConfig, fieldName, trimmed)
		}
	}
	return trimmed, nil
}

// ValidateScalarScriptURL accepts either an https:// URL with no embedded credentials
// or a clean root-relative self-hosted script path such as "/vendor/scalar.js".
func ValidateScalarScriptURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%w: OPENAPI_SCALAR_CDN_URL must not be empty", ErrInvalidConfig)
	}
	for i := 0; i < len(trimmed); i++ {
		b := trimmed[i]
		if b <= 0x20 || b >= 0x7f || b == '<' || b == '>' || b == '"' || b == '\'' || b == '`' || b == '\\' {
			return "", fmt.Errorf("%w: OPENAPI_SCALAR_CDN_URL contains forbidden characters", ErrInvalidConfig)
		}
	}

	if strings.HasPrefix(trimmed, "/") {
		if strings.HasPrefix(trimmed, "//") || len(trimmed) < 2 || strings.Contains(trimmed, "..") {
			return "", fmt.Errorf("%w: invalid relative OPENAPI_SCALAR_CDN_URL %q", ErrInvalidConfig, trimmed)
		}
		return trimmed, nil
	}

	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("%w: invalid OPENAPI_SCALAR_CDN_URL: %v", ErrInvalidConfig, err)
	}
	if !strings.EqualFold(parsed.Scheme, "https") {
		return "", fmt.Errorf("%w: OPENAPI_SCALAR_CDN_URL scheme %q is not allowed; expected https:// or root-relative path", ErrInvalidConfig, parsed.Scheme)
	}
	if parsed.Host == "" {
		return "", fmt.Errorf("%w: OPENAPI_SCALAR_CDN_URL must include a host", ErrInvalidConfig)
	}
	if parsed.User != nil {
		return "", fmt.Errorf("%w: OPENAPI_SCALAR_CDN_URL must not embed credentials", ErrInvalidConfig)
	}
	return parsed.String(), nil
}

// ValidateHeaderName ensures raw is a safe ASCII HTTP header name token, normalized lowercase.
func ValidateHeaderName(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 128 {
		return "", fmt.Errorf("%w: invalid OPENAPI_API_KEY_HEADER %q", ErrInvalidConfig, trimmed)
	}
	for i := 0; i < len(trimmed); i++ {
		b := trimmed[i]
		isAlphaNum := (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
		if !isAlphaNum && b != '-' && b != '_' {
			return "", fmt.Errorf("%w: invalid OPENAPI_API_KEY_HEADER %q", ErrInvalidConfig, trimmed)
		}
	}
	return strings.ToLower(trimmed), nil
}

// SanitizeStoragePrefix ensures a clean localStorage namespace prefix, falling back to DefaultStoragePrefix.
func SanitizeStoragePrefix(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 64 {
		return DefaultStoragePrefix
	}
	for i := 0; i < len(trimmed); i++ {
		b := trimmed[i]
		isAlphaNum := (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
		if !isAlphaNum && b != '-' && b != '_' && b != '.' && b != ':' {
			return DefaultStoragePrefix
		}
	}
	return trimmed
}

func sanitizeScriptURLForLog(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "/") && !strings.HasPrefix(trimmed, "//") {
		if idx := strings.IndexAny(trimmed, "?#"); idx >= 0 {
			return trimmed[:idx]
		}
		return trimmed
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "[INVALID_URL]"
	}
	if parsed.User != nil {
		parsed.User = url.User("[REDACTED]")
	}
	if parsed.RawQuery != "" {
		parsed.RawQuery = "[REDACTED]"
	}
	parsed.Fragment = ""
	return parsed.String()
}

// String redacts credentials and query strings from ScalarCDNURL when logging Config.
func (c Config) String() string {
	return fmt.Sprintf("Config{Enabled:%v, DocsPath:%q, SpecPath:%q, ScalarCDNURL:%q, DefaultTheme:%q}",
		c.Enabled, c.DocsPath, c.SpecPath, sanitizeScriptURLForLog(c.ScalarCDNURL), c.DefaultTheme)
}
