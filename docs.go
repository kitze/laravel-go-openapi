package openapi

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"strings"
)

type cspNonceContextKey struct{}

// WithCSPNonce attaches a per-request Content-Security-Policy nonce to ctx.
// When present, the Scalar HTML renderer attaches nonce="..." to every <style> and <script> tag.
func WithCSPNonce(ctx context.Context, nonce string) context.Context {
	return context.WithValue(ctx, cspNonceContextKey{}, nonce)
}

// CSPNonceFromContext retrieves the CSP nonce attached to ctx, if any.
func CSPNonceFromContext(ctx context.Context) string {
	v, _ := ctx.Value(cspNonceContextKey{}).(string)
	return normalizeNonce(v)
}

// DocsRenderOptions configures rendering of the zero-build interactive Scalar API docs page.
type DocsRenderOptions struct {
	Title           string
	Subtitle        string
	SpecURL         string
	ScalarCDNURL    string
	ScalarIntegrity string
	DefaultTheme    Theme
	APIKeyHeader    string
	StoragePrefix   string
	InlineSpec      *Spec
	Nonce           string
}

// String redacts Nonce and sanitizes ScalarCDNURL when logging DocsRenderOptions.
func (o DocsRenderOptions) String() string {
	nonce := ""
	if strings.TrimSpace(o.Nonce) != "" {
		nonce = "[REDACTED]"
	}
	return fmt.Sprintf("DocsRenderOptions{Title:%q, SpecURL:%q, ScalarCDNURL:%q, DefaultTheme:%q, Nonce:%q}",
		o.Title, o.SpecURL, sanitizeScriptURLForLog(o.ScalarCDNURL), o.DefaultTheme, nonce)
}

// Validate strictly validates security-sensitive fields on DocsRenderOptions.
func (o DocsRenderOptions) Validate() error {
	if _, err := ValidateRoutePath(o.SpecURL, "OPENAPI_SPEC_PATH"); err != nil {
		return err
	}
	if _, err := ValidateScalarScriptURL(o.ScalarCDNURL); err != nil {
		return err
	}
	if _, err := ValidateHeaderName(o.APIKeyHeader); err != nil {
		return err
	}
	if _, err := ValidateIntegrity(o.ScalarIntegrity); err != nil {
		return err
	}
	return nil
}

// OptionsFromConfig builds DocsRenderOptions from a spec, Config, optional appName fallback, and nonce.
// Falls back to safe defaults if any URL/path is malformed (use TryOptionsFromConfig for strict validation).
func OptionsFromConfig(spec *Spec, cfg Config, appName, nonce string) DocsRenderOptions {
	var specTitle string
	var inline *Spec
	if spec != nil {
		specTitle = spec.Info.Title
		if cfg.AllowInlineSpec {
			inline = spec
		}
	}

	specURL, err := ValidateRoutePath(cfg.SpecPath, "OPENAPI_SPEC_PATH")
	if err != nil {
		specURL = DefaultSpecPath
	}
	cdnURL, err := ValidateScalarScriptURL(cfg.ScalarCDNURL)
	if err != nil {
		cdnURL = DefaultScalarCDNURL
	}
	apiKeyHeader, err := ValidateHeaderName(cfg.APIKeyHeader)
	if err != nil {
		apiKeyHeader = DefaultAPIKeyHeader
	}
	integrity, err := ValidateIntegrity(cfg.ScalarIntegrity)
	if err != nil {
		integrity = ""
	}
	subtitle := strings.TrimSpace(cfg.Subtitle)
	if subtitle == "" {
		subtitle = DefaultSubtitle
	}

	return DocsRenderOptions{
		Title:           cfg.ResolveTitle(specTitle, appName),
		Subtitle:        subtitle,
		SpecURL:         specURL,
		ScalarCDNURL:    cdnURL,
		ScalarIntegrity: integrity,
		DefaultTheme:    ParseTheme(string(cfg.DefaultTheme)),
		APIKeyHeader:    apiKeyHeader,
		StoragePrefix:   SanitizeStoragePrefix(cfg.StoragePrefix),
		InlineSpec:      inline,
		Nonce:           normalizeNonce(nonce),
	}
}

// TryOptionsFromConfig strictly validates Config fields and constructs DocsRenderOptions.
func TryOptionsFromConfig(spec *Spec, cfg Config, appName, nonce string) (DocsRenderOptions, error) {
	specURL, err := ValidateRoutePath(cfg.SpecPath, "OPENAPI_SPEC_PATH")
	if err != nil {
		return DocsRenderOptions{}, err
	}
	cdnURL, err := ValidateScalarScriptURL(cfg.ScalarCDNURL)
	if err != nil {
		return DocsRenderOptions{}, err
	}
	apiKeyHeader, err := ValidateHeaderName(cfg.APIKeyHeader)
	if err != nil {
		return DocsRenderOptions{}, err
	}
	integrity, err := ValidateIntegrity(cfg.ScalarIntegrity)
	if err != nil {
		return DocsRenderOptions{}, err
	}

	var specTitle string
	var inline *Spec
	if spec != nil {
		specTitle = spec.Info.Title
		if cfg.AllowInlineSpec {
			inline = spec
		}
	}

	return DocsRenderOptions{
		Title:           cfg.ResolveTitle(specTitle, appName),
		Subtitle:        strings.TrimSpace(cfg.Subtitle),
		SpecURL:         specURL,
		ScalarCDNURL:    cdnURL,
		ScalarIntegrity: integrity,
		DefaultTheme:    ParseTheme(string(cfg.DefaultTheme)),
		APIKeyHeader:    apiKeyHeader,
		StoragePrefix:   SanitizeStoragePrefix(cfg.StoragePrefix),
		InlineSpec:      inline,
		Nonce:           normalizeNonce(nonce),
	}, nil
}

// RenderDocsHTML renders the standalone Scalar API Reference HTML page from spec and cfg.
func RenderDocsHTML(spec *Spec, cfg Config, nonce string) string {
	opts := OptionsFromConfig(spec, cfg, "", nonce)
	return RenderDocsHTMLWithOptions(opts)
}

// TryRenderDocsHTML strictly validates config fields before rendering the Scalar HTML document.
func TryRenderDocsHTML(spec *Spec, cfg Config, appName, nonce string) (string, error) {
	opts, err := TryOptionsFromConfig(spec, cfg, appName, nonce)
	if err != nil {
		return "", err
	}
	return renderDocsHTMLStrict(opts)
}

type embeddedClientConfig struct {
	SpecURL       string `json:"specUrl"`
	InlineSpec    *Spec  `json:"inlineSpec"`
	DefaultTheme  Theme  `json:"defaultTheme"`
	APIKeyHeader  string `json:"apiKeyHeader"`
	StoragePrefix string `json:"storagePrefix"`
}

// RenderDocsHTMLWithOptions renders a complete, zero-build, CSP-friendly Scalar UI HTML page
// with Light / Dark / System theme toggle and persisted x-api-key + Bearer localStorage auth.
func RenderDocsHTMLWithOptions(opts DocsRenderOptions) string {
	htmlDoc, _ := renderDocsHTML(opts, false)
	return htmlDoc
}

func renderDocsHTMLStrict(opts DocsRenderOptions) (string, error) {
	return renderDocsHTML(opts, true)
}

func renderDocsHTML(opts DocsRenderOptions, strict bool) (string, error) {
	safeScalarURL, err := ValidateScalarScriptURL(opts.ScalarCDNURL)
	if err != nil {
		if strict {
			return "", err
		}
		safeScalarURL = DefaultScalarCDNURL
	}
	safeSpecURL, err := ValidateRoutePath(opts.SpecURL, "OPENAPI_SPEC_PATH")
	if err != nil {
		if strict {
			return "", err
		}
		safeSpecURL = DefaultSpecPath
	}
	safeAPIKeyHeader, err := ValidateHeaderName(opts.APIKeyHeader)
	if err != nil {
		if strict {
			return "", err
		}
		safeAPIKeyHeader = DefaultAPIKeyHeader
	}
	safeIntegrity, err := ValidateIntegrity(opts.ScalarIntegrity)
	if err != nil {
		if strict {
			return "", err
		}
		safeIntegrity = ""
	}
	safeStoragePrefix := SanitizeStoragePrefix(opts.StoragePrefix)

	title := strings.TrimSpace(opts.Title)
	if title == "" {
		title = "API Reference"
	}
	subtitle := strings.TrimSpace(opts.Subtitle)

	escapedTitle := HTMLEscape(title)
	escapedSubtitle := HTMLEscape(subtitle)
	escapedSpecURL := HTMLEscape(safeSpecURL)
	escapedScalarURL := HTMLEscape(safeScalarURL)
	escapedAPIKeyHeader := HTMLEscape(safeAPIKeyHeader)

	nonceAttr := ""
	if cleanNonce := normalizeNonce(opts.Nonce); cleanNonce != "" {
		nonceAttr = fmt.Sprintf(` nonce="%s"`, HTMLEscape(cleanNonce))
	}
	integrityAttr := ""
	if safeIntegrity != "" {
		integrityAttr = fmt.Sprintf(` integrity="%s" crossorigin="anonymous"`, HTMLEscape(safeIntegrity))
	}

	clientCfg := embeddedClientConfig{
		SpecURL:       safeSpecURL,
		InlineSpec:    opts.InlineSpec,
		DefaultTheme:  ParseTheme(string(opts.DefaultTheme)),
		APIKeyHeader:  safeAPIKeyHeader,
		StoragePrefix: safeStoragePrefix,
	}
	embeddedConfigJSON, err := SafeJSONForScript(clientCfg)
	if err != nil {
		if strict {
			return "", fmt.Errorf("openapi: failed to serialize embedded docs config: %w", err)
		}
		// Drop only the unserializable inline spec so validated SpecURL, theme,
		// API key header, and storage namespace are never replaced with unrelated defaults.
		clientCfg.InlineSpec = nil
		embeddedConfigJSON, _ = SafeJSONForScript(clientCfg)
	}

	subtitleMarkup := ""
	if subtitle != "" {
		subtitleMarkup = fmt.Sprintf(`<div class="docs-toolbar__subtitle">%s</div>`, escapedSubtitle)
	}

	replacer := strings.NewReplacer(
		"__ESCAPED_TITLE__", escapedTitle,
		"__SUBTITLE_MARKUP__", subtitleMarkup,
		"__ESCAPED_SPEC_URL__", escapedSpecURL,
		"__ESCAPED_SCALAR_URL__", escapedScalarURL,
		"__INTEGRITY_ATTR__", integrityAttr,
		"__ESCAPED_API_KEY_HEADER__", escapedAPIKeyHeader,
		"__NONCE_ATTR__", nonceAttr,
		"__EMBEDDED_CONFIG_JSON__", embeddedConfigJSON,
	)
	return replacer.Replace(scalarDocsTemplate), nil
}

// HTMLEscape escapes HTML text and attribute metacharacters (&, <, >, ", ').
func HTMLEscape(input string) string {
	return html.EscapeString(input)
}

// SafeJSONForScript serializes value to JSON safe for embedding inside an inline <script> tag.
// Escapes < (\u003c), > (\u003e), & (\u0026), U+2028 (\u2028), and U+2029 (\u2029).
func SafeJSONForScript(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	// Go's json.Marshal already escapes <, >, &, U+2028, U+2029 by default,
	// and we additionally guard against any unescaped occurrences defensively.
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range string(raw) {
		switch r {
		case '<':
			b.WriteString(`\u003c`)
		case '>':
			b.WriteString(`\u003e`)
		case '&':
			b.WriteString(`\u0026`)
		case '\u2028':
			b.WriteString(`\u2028`)
		case '\u2029':
			b.WriteString(`\u2029`)
		default:
			b.WriteRune(r)
		}
	}
	return b.String(), nil
}

func normalizeNonce(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] < 0x20 || trimmed[i] == 0x7f {
			return ""
		}
	}
	return trimmed
}

const scalarDocsTemplate = `<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1" />
    <title>__ESCAPED_TITLE__</title>
    <style__NONCE_ATTR__>
      :root {
        color-scheme: light;
        --docs-bg: #f4f7fb;
        --docs-fg: #0f172a;
        --docs-muted: #475569;
        --docs-panel: rgba(255, 255, 255, 0.9);
        --docs-input-bg: #ffffff;
        --docs-border: rgba(15, 23, 42, 0.12);
        --docs-shadow: 0 12px 32px rgba(15, 23, 42, 0.08);
        --docs-accent: #2563eb;
        --docs-accent-fg: #ffffff;
        --docs-success: #16a34a;
      }

      :root[data-theme="dark"] {
        color-scheme: dark;
        --docs-bg: #090d14;
        --docs-fg: #e5edf7;
        --docs-muted: #94a3b8;
        --docs-panel: rgba(12, 18, 28, 0.9);
        --docs-input-bg: rgba(15, 23, 42, 0.92);
        --docs-border: rgba(148, 163, 184, 0.18);
        --docs-shadow: 0 18px 42px rgba(0, 0, 0, 0.48);
        --docs-accent: #60a5fa;
        --docs-accent-fg: #061224;
        --docs-success: #4ade80;
      }

      * { box-sizing: border-box; }
      html, body {
        margin: 0;
        padding: 0;
        min-height: 100%;
        background: var(--docs-bg);
        color: var(--docs-fg);
        font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
      }

      .docs-header {
        position: sticky;
        top: 0;
        z-index: 40;
        border-bottom: 1px solid var(--docs-border);
        background: var(--docs-panel);
        backdrop-filter: blur(16px);
        box-shadow: var(--docs-shadow);
      }

      .docs-toolbar {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: 12px 16px;
        padding: 12px 20px;
      }

      .docs-toolbar__brand {
        display: flex;
        flex-direction: column;
        gap: 2px;
        min-width: 0;
      }

      .docs-toolbar__title {
        font-size: 14px;
        font-weight: 700;
        letter-spacing: 0.04em;
        line-height: 1.3;
      }

      .docs-toolbar__subtitle {
        font-size: 12px;
        color: var(--docs-muted);
        line-height: 1.3;
      }

      .docs-toolbar__actions {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: 8px;
      }

      .docs-btn {
        display: inline-flex;
        align-items: center;
        justify-content: center;
        gap: 6px;
        min-height: 36px;
        padding: 0 14px;
        border: 1px solid var(--docs-border);
        border-radius: 999px;
        background: transparent;
        color: inherit;
        font: inherit;
        font-size: 13px;
        font-weight: 600;
        text-decoration: none;
        cursor: pointer;
        transition: border-color 120ms ease, background-color 120ms ease;
      }

      .docs-btn:hover {
        border-color: var(--docs-accent);
      }

      .docs-btn--primary {
        border-color: transparent;
        background: var(--docs-accent);
        color: var(--docs-accent-fg);
      }

      .docs-dot {
        width: 7px;
        height: 7px;
        border-radius: 999px;
        background: var(--docs-muted);
        opacity: 0.45;
      }

      .docs-dot[data-active="true"] {
        background: var(--docs-success);
        opacity: 1;
      }

      .docs-credentials {
        border-top: 1px solid var(--docs-border);
        padding: 12px 20px 14px;
      }

      .docs-credentials[hidden] {
        display: none;
      }

      .docs-credentials__form {
        display: flex;
        flex-wrap: wrap;
        align-items: flex-end;
        gap: 10px 14px;
      }

      .docs-field {
        display: flex;
        flex-direction: column;
        gap: 4px;
        flex: 1 1 240px;
        min-width: 200px;
      }

      .docs-field__label {
        font-size: 12px;
        font-weight: 600;
        color: var(--docs-muted);
      }

      .docs-field__input {
        min-height: 36px;
        padding: 6px 12px;
        border: 1px solid var(--docs-border);
        border-radius: 8px;
        background: var(--docs-input-bg);
        color: var(--docs-fg);
        font: inherit;
        font-size: 13px;
      }

      .docs-credentials__buttons {
        display: flex;
        align-items: center;
        gap: 8px;
      }

      .docs-credentials__status {
        font-size: 12px;
        color: var(--docs-muted);
        margin-top: 8px;
      }

      #scalar-app {
        min-height: calc(100vh - 64px);
      }

      :root[data-theme="dark"] #scalar-app,
      body.dark-mode #scalar-app {
        --scalar-background-1: #090d14;
        --scalar-background-2: #0f1623;
        --scalar-background-3: #162033;
        --scalar-color-1: #e5edf7;
        --scalar-color-2: #cbd5e1;
        --scalar-color-3: #94a3b8;
        --scalar-border-color: rgba(148, 163, 184, 0.18);
        --scalar-sidebar-background-1: #090d14;
        --scalar-sidebar-color-1: #e5edf7;
        --scalar-sidebar-color-2: #94a3b8;
        --scalar-sidebar-border-color: rgba(148, 163, 184, 0.18);
        background: var(--docs-bg);
        color: var(--docs-fg);
      }

      .docs-fallback {
        max-width: 680px;
        margin: 48px auto;
        padding: 24px;
        border: 1px solid var(--docs-border);
        border-radius: 12px;
        background: var(--docs-panel);
      }
    </style>
    <script__NONCE_ATTR__>
      (() => {
        const DOCS_CONFIG = __EMBEDDED_CONFIG_JSON__;
        const STORAGE_KEYS = {
          theme: DOCS_CONFIG.storagePrefix + ":theme",
          apiKey: DOCS_CONFIG.storagePrefix + ":api-key",
          bearerToken: DOCS_CONFIG.storagePrefix + ":bearer-token",
        };
        const VALID_THEMES = ["system", "light", "dark"];
        const systemThemeQuery = window.matchMedia("(prefers-color-scheme: dark)");

        const storage = {
          get(key) {
            try {
              return window.localStorage.getItem(key);
            } catch {
              return null;
            }
          },
          set(key, value) {
            try {
              if (value) {
                window.localStorage.setItem(key, value);
              } else {
                window.localStorage.removeItem(key);
              }
            } catch {}
          },
        };

        let currentTheme = (() => {
          const stored = storage.get(STORAGE_KEYS.theme);
          if (stored && VALID_THEMES.includes(stored)) {
            return stored;
          }
          return VALID_THEMES.includes(DOCS_CONFIG.defaultTheme)
            ? DOCS_CONFIG.defaultTheme
            : "system";
        })();

        const getThemePreference = () => currentTheme;

        const setThemePreference = (next) => {
          if (VALID_THEMES.includes(next)) {
            currentTheme = next;
            storage.set(STORAGE_KEYS.theme, next);
          }
          return currentTheme;
        };

        const resolveTheme = (theme) =>
          theme === "system"
            ? (systemThemeQuery.matches ? "dark" : "light")
            : (theme === "dark" ? "dark" : "light");

        const applyDocumentTheme = (theme) => {
          const resolved = resolveTheme(theme);
          const isDark = resolved === "dark";
          document.documentElement.dataset.theme = resolved;
          document.documentElement.classList.toggle("dark", isDark);
          document.documentElement.classList.toggle("dark-mode", isDark);
          document.documentElement.classList.toggle("light-mode", !isDark);
          if (document.body) {
            document.body.classList.toggle("dark-mode", isDark);
            document.body.classList.toggle("light-mode", !isDark);
          }
          const appEl = document.getElementById("scalar-app");
          if (appEl) {
            appEl.classList.toggle("dark-mode", isDark);
            appEl.classList.toggle("light-mode", !isDark);
          }
          storage.set("colorMode", resolved);
          return resolved;
        };

        applyDocumentTheme(getThemePreference());

        window.__LARAVEL_OPENAPI_DOCS__ = {
          config: DOCS_CONFIG,
          keys: STORAGE_KEYS,
          themes: VALID_THEMES,
          storage,
          systemThemeQuery,
          getThemePreference,
          setThemePreference,
          resolveTheme,
          applyDocumentTheme,
        };
      })();
    </script>
  </head>
  <body>
    <header class="docs-header">
      <div class="docs-toolbar">
        <div class="docs-toolbar__brand">
          <div class="docs-toolbar__title">__ESCAPED_TITLE__</div>
          __SUBTITLE_MARKUP__
        </div>
        <div class="docs-toolbar__actions">
          <button id="credentials-toggle" class="docs-btn" type="button" aria-expanded="false" aria-controls="credentials-panel">
            <span id="credentials-dot" class="docs-dot" data-active="false"></span>
            <span id="credentials-toggle-label">Auth</span>
          </button>
          <a class="docs-btn" href="__ESCAPED_SPEC_URL__" target="_blank" rel="noopener noreferrer">OpenAPI JSON</a>
          <button id="theme-toggle" class="docs-btn" type="button">Theme: system</button>
        </div>
      </div>
      <section id="credentials-panel" class="docs-credentials" hidden>
        <form id="credentials-form" class="docs-credentials__form" autocomplete="off">
          <label class="docs-field">
            <span class="docs-field__label">API Key (__ESCAPED_API_KEY_HEADER__)</span>
            <input id="api-key-input" class="docs-field__input" type="password" placeholder="Saved locally and attached as __ESCAPED_API_KEY_HEADER__" autocomplete="off" spellcheck="false" />
          </label>
          <label class="docs-field">
            <span class="docs-field__label">Bearer Token (Authorization)</span>
            <input id="bearer-token-input" class="docs-field__input" type="password" placeholder="Saved locally and attached as Authorization: Bearer ..." autocomplete="off" spellcheck="false" />
          </label>
          <div class="docs-credentials__buttons">
            <button id="credentials-save" class="docs-btn docs-btn--primary" type="submit">Save</button>
            <button id="credentials-clear" class="docs-btn" type="button">Clear</button>
          </div>
        </form>
        <div id="credentials-status" class="docs-credentials__status"></div>
      </section>
    </header>
    <main id="scalar-app"></main>
    <script src="__ESCAPED_SCALAR_URL__"__INTEGRITY_ATTR____NONCE_ATTR__></script>
    <script__NONCE_ATTR__>
      (() => {
        const runtime = window.__LARAVEL_OPENAPI_DOCS__;
        if (!runtime) {
          return;
        }

        const {
          config,
          keys,
          themes,
          storage,
          systemThemeQuery,
          getThemePreference,
          setThemePreference,
          resolveTheme,
          applyDocumentTheme,
        } = runtime;

        const themeButton = document.getElementById("theme-toggle");
        const credsToggle = document.getElementById("credentials-toggle");
        const credsPanel = document.getElementById("credentials-panel");
        const credsForm = document.getElementById("credentials-form");
        const credsDot = document.getElementById("credentials-dot");
        const credsLabel = document.getElementById("credentials-toggle-label");
        const credsStatus = document.getElementById("credentials-status");
        const apiKeyInput = document.getElementById("api-key-input");
        const bearerInput = document.getElementById("bearer-token-input");
        const clearButton = document.getElementById("credentials-clear");

        let scalarInstance = null;

        const formatBearer = (token) =>
          /^bearer\s+/i.test(token) ? token : "Bearer " + token;

        const buildScalarConfig = (resolvedTheme) => {
          const scalarConfig = {
            darkMode: resolvedTheme === "dark",
            forceDarkModeState: resolvedTheme,
            hideDarkModeToggle: true,
            hideClientButton: true,
            showDeveloperTools: "never",
            persistAuth: true,
            onBeforeRequest({ request }) {
              const savedApiKey = (storage.get(keys.apiKey) || "").trim();
              const savedBearer = (storage.get(keys.bearerToken) || "").trim();
              if (request && request.headers) {
                if (savedApiKey && !request.headers.get(config.apiKeyHeader)) {
                  request.headers.set(config.apiKeyHeader, savedApiKey);
                }
                if (savedBearer && !request.headers.get("authorization")) {
                  request.headers.set("authorization", formatBearer(savedBearer));
                }
              }
              return { request };
            },
          };

          if (config.inlineSpec !== null) {
            scalarConfig.content = config.inlineSpec;
          } else {
            scalarConfig.url = config.specUrl;
          }

          return scalarConfig;
        };

        const syncScalar = (resolvedTheme) => {
          if (scalarInstance && typeof scalarInstance.updateConfiguration === "function") {
            scalarInstance.updateConfiguration(buildScalarConfig(resolvedTheme));
          }
        };

        const syncThemeUi = () => {
          const pref = getThemePreference();
          const resolved = applyDocumentTheme(pref);
          if (themeButton) {
            themeButton.textContent =
              pref === "system"
                ? "Theme: system (" + resolved + ")"
                : "Theme: " + pref;
          }
          syncScalar(resolved);
        };

        const syncCredentialsUi = (statusMessage) => {
          const savedApiKey = (storage.get(keys.apiKey) || "").trim();
          const savedBearer = (storage.get(keys.bearerToken) || "").trim();
          const activeParts = [];
          if (savedApiKey) {
            activeParts.push(config.apiKeyHeader);
          }
          if (savedBearer) {
            activeParts.push("Bearer");
          }
          if (credsDot) {
            credsDot.dataset.active = activeParts.length > 0 ? "true" : "false";
          }
          if (credsLabel) {
            credsLabel.textContent =
              activeParts.length > 0
                ? "Auth (" + activeParts.join(" + ") + ")"
                : "Auth";
          }
          if (credsStatus) {
            if (statusMessage) {
              credsStatus.textContent = statusMessage;
            } else if (activeParts.length > 0) {
              credsStatus.textContent =
                "Stored in browser localStorage and auto-attached to Try It requests: " +
                activeParts.join(", ") +
                ".";
            } else {
              credsStatus.textContent =
                "Optional: credentials saved here stay in your browser localStorage and are attached automatically to Try It requests.";
            }
          }
        };

        if (apiKeyInput) {
          apiKeyInput.value = storage.get(keys.apiKey) || "";
        }
        if (bearerInput) {
          bearerInput.value = storage.get(keys.bearerToken) || "";
        }

        if (themeButton) {
          themeButton.addEventListener("click", () => {
            const current = getThemePreference();
            const next = themes[(themes.indexOf(current) + 1) % themes.length];
            setThemePreference(next);
            syncThemeUi();
          });
        }

        if (typeof systemThemeQuery.addEventListener === "function") {
          systemThemeQuery.addEventListener("change", () => {
            if (getThemePreference() === "system") {
              syncThemeUi();
            }
          });
        }

        if (credsToggle && credsPanel) {
          credsToggle.addEventListener("click", () => {
            const willOpen = credsPanel.hidden;
            credsPanel.hidden = !willOpen;
            credsToggle.setAttribute("aria-expanded", willOpen ? "true" : "false");
          });
        }

        if (credsForm) {
          credsForm.addEventListener("submit", (event) => {
            event.preventDefault();
            const nextApiKey = apiKeyInput ? apiKeyInput.value.trim() : "";
            const nextBearer = bearerInput ? bearerInput.value.trim() : "";
            storage.set(keys.apiKey, nextApiKey);
            storage.set(keys.bearerToken, nextBearer);
            syncCredentialsUi("Saved credentials to browser localStorage.");
            syncScalar(resolveTheme(getThemePreference()));
          });
        }

        if (clearButton) {
          clearButton.addEventListener("click", () => {
            storage.set(keys.apiKey, "");
            storage.set(keys.bearerToken, "");
            if (apiKeyInput) {
              apiKeyInput.value = "";
            }
            if (bearerInput) {
              bearerInput.value = "";
            }
            syncCredentialsUi("Cleared saved credentials.");
            syncScalar(resolveTheme(getThemePreference()));
          });
        }

        syncThemeUi();
        syncCredentialsUi();

        const resolvedTheme = resolveTheme(getThemePreference());
        if (window.Scalar && typeof window.Scalar.createApiReference === "function") {
          scalarInstance = window.Scalar.createApiReference(
            "#scalar-app",
            buildScalarConfig(resolvedTheme)
          );
          applyDocumentTheme(getThemePreference());
          requestAnimationFrame(() => applyDocumentTheme(getThemePreference()));
        } else {
          const container = document.getElementById("scalar-app");
          if (container) {
            const box = document.createElement("div");
            box.className = "docs-fallback";
            const heading = document.createElement("h2");
            heading.textContent = "Interactive API docs failed to load";
            const msg = document.createElement("p");
            msg.textContent =
              "Scalar API Reference script could not be loaded. You can still inspect the raw OpenAPI 3.1 JSON specification directly.";
            const link = document.createElement("a");
            link.className = "docs-btn";
            link.href = config.specUrl;
            link.textContent = "Open " + config.specUrl;
            box.appendChild(heading);
            box.appendChild(msg);
            box.appendChild(link);
            container.appendChild(box);
          }
        }
      })();
    </script>
  </body>
</html>
`
