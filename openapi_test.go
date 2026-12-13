package openapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/kitze/laravel-go-openapi"
)

func sampleSpec() *openapi.Spec {
	return openapi.NewSpec("Zero To Shipped API", "2.1.0").
		WithSummary("REST API for Zero To Shipped").
		WithDescription("Full-stack SaaS REST API supporting API keys and Bearer tokens.").
		WithTermsOfService("https://zerotoshipped.com/terms").
		WithContact(openapi.Contact{Name: "Kitze", URL: "https://kitze.io", Email: "kitze@kitze.io"}).
		WithLicense(openapi.MITLicense()).
		AddServer(openapi.NewServer("https://api.zerotoshipped.com", "Production")).
		AddServer(openapi.NewServer("http://localhost:8000", "Local dev")).
		AddTag(openapi.NewTag("Projects", "Project management")).
		AddTag(openapi.NewTag("Health", "Service health")).
		AddSecurityScheme("apiKeyAuth", openapi.APIKeyHeaderScheme("x-api-key").WithDescription("Workspace API key")).
		AddSecurityScheme("bearerAuth", openapi.BearerSecurityScheme("JWT").WithDescription("Session bearer token")).
		AddSecurityScheme("queryKey", openapi.APIKeyQueryScheme("api_key")).
		AddSecurityScheme("oauth2", openapi.OAuth2AuthorizationCodeScheme(
			"https://auth.example.com/oauth/authorize",
			"https://auth.example.com/oauth/token",
			map[string]string{
				"projects:read":  "Read projects",
				"projects:write": "Modify projects",
			},
		)).
		AddSecurity("apiKeyAuth").
		AddSchema("Project", openapi.ObjectSchema(map[string]*openapi.Schema{
			"id":          openapi.StringFormatSchema("uuid"),
			"name":        openapi.StringSchema().WithDescription("Project name"),
			"description": openapi.StringSchema().Nullable(),
			"status":      openapi.EnumStringsSchema("active", "archived"),
			"stars":       openapi.IntegerFormatSchema("int64"),
			"rating":      openapi.NumberSchema(),
			"public":      openapi.BooleanSchema(),
			"tags":        openapi.ArraySchema(openapi.StringSchema()),
			"owner":       openapi.SchemaRef("Owner").Nullable(),
		}, "id", "name", "status")).
		AddSchema("Owner", openapi.ObjectSchema(map[string]*openapi.Schema{
			"id":    openapi.StringSchema(),
			"email": openapi.StringFormatSchema("email"),
		}, "id")).
		Get("/api/v1/projects", openapi.NewOperation().
			WithSummary("List projects").
			WithDescription("Returns paginated projects for the caller.").
			WithOperationID("listProjects").
			WithTag("Projects").
			AddParameter(openapi.QueryParam("limit", openapi.IntegerSchema(), false).WithDescription("Max items to return").WithExample(25)).
			AddParameter(openapi.HeaderParam("x-request-id", openapi.StringSchema(), false)).
			WithJSONResponse(200, "Paginated project list", openapi.ArraySchema(openapi.SchemaRef("Project"))),
		).
		Post("/api/v1/projects", openapi.NewOperation().
			WithSummary("Create project").
			WithOperationID("createProject").
			WithTag("Projects").
			WithSecurity("bearerAuth", "projects:write").
			WithJSONRequestBody(openapi.ObjectSchema(map[string]*openapi.Schema{"name": openapi.StringSchema()}, "name"), true).
			WithJSONResponse(201, "Created project", openapi.SchemaRef("Project")).
			AddStatusResponse(422, openapi.NewResponse("Validation failed")),
		).
		AddPath("/api/v1/projects/{id}", openapi.NewPathItem().
			WithGet(openapi.NewOperation().
				WithSummary("Get project").
				AddParameter(openapi.PathParam("id", openapi.StringFormatSchema("uuid"))).
				WithJSONResponse(200, "Project details", openapi.SchemaRef("Project")),
			).
			WithDelete(openapi.NewOperation().
				WithSummary("Delete project").
				AddParameter(openapi.PathParam("id", openapi.StringFormatSchema("uuid"))).
				WithDeprecated(true).
				AddStatusResponse(204, openapi.NewResponse("Deleted")),
			),
		).
		Get("/api/v1/health", openapi.NewOperation().
			WithSummary("Health check").
			WithTag("Health").
			NoSecurity().
			WithJSONResponse(200, "OK", openapi.ObjectSchema(map[string]*openapi.Schema{"ok": openapi.BooleanSchema()}, "ok")),
		)
}

type testNonceMiddleware struct{ nonce string }

func (m testNonceMiddleware) Handle(r *web.Request, next web.Next) *web.Response {
	return next(r.WithContext(openapi.WithCSPNonce(r.Context(), m.nonce)))
}

func newTestApp(t testing.TB, pkg *openapi.Service, envVars map[string]string, optsFn func(*laravel.Options)) *laravel.App {
	t.Helper()

	vars := map[string]string{
		"APP_ENV":  "testing",
		"APP_KEY":  crypt.GenerateKey(crypt.AES256CBC),
		"APP_NAME": "Zero To Shipped",
	}
	for k, v := range envVars {
		vars[k] = v
	}
	env := config.NewEnv(vars)

	opts := laravel.Options{
		Config:   config.FromEnv(env),
		Env:      env,
		Packages: []laravel.Package{pkg},
	}
	if optsFn != nil {
		optsFn(&opts)
	}
	app, err := laravel.New(opts)
	if err != nil {
		t.Fatalf("laravel.New: %v", err)
	}
	t.Cleanup(func() { _ = app.Close() })
	return app
}

func getReq(t testing.TB, app http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

func TestOpenAPI31BuilderSerializationSchemasAndValidation(t *testing.T) {
	t.Parallel()

	spec := sampleSpec()
	if err := spec.Validate(); err != nil {
		t.Fatalf("sampleSpec.Validate: %v", err)
	}

	compact, err := spec.ToJSON()
	if err != nil {
		t.Fatalf("ToJSON: %v", err)
	}
	pretty, err := spec.ToPrettyJSON()
	if err != nil {
		t.Fatalf("ToPrettyJSON: %v", err)
	}
	if !strings.Contains(string(pretty), "\n") {
		t.Fatalf("pretty JSON should contain newlines")
	}

	var parsed map[string]any
	if err := json.Unmarshal(compact, &parsed); err != nil {
		t.Fatalf("unmarshal compact JSON: %v", err)
	}
	if parsed["openapi"] != openapi.OpenAPIVersion {
		t.Fatalf("openapi = %v, want %s", parsed["openapi"], openapi.OpenAPIVersion)
	}

	// Verify OpenAPI 3.1 nullable type array and nullable $ref anyOf.
	schemas := parsed["components"].(map[string]any)["schemas"].(map[string]any)
	projProps := schemas["Project"].(map[string]any)["properties"].(map[string]any)
	descTypes := projProps["description"].(map[string]any)["type"].([]any)
	if len(descTypes) != 2 || descTypes[0] != "string" || descTypes[1] != "null" {
		t.Fatalf("nullable string type = %v, want [string null]", descTypes)
	}
	ownerAnyOf := projProps["owner"].(map[string]any)["anyOf"].([]any)
	if len(ownerAnyOf) != 2 || ownerAnyOf[0].(map[string]any)["$ref"] != "#/components/schemas/Owner" {
		t.Fatalf("nullable $ref anyOf = %v", ownerAnyOf)
	}

	// Idempotent double nullable.
	dbl := openapi.IntegerSchema().Nullable().Nullable()
	dblRaw, _ := json.Marshal(dbl)
	if string(dblRaw) != `{"type":["integer","null"]}` {
		t.Fatalf("double nullable = %s", string(dblRaw))
	}

	// Merged GET + POST on same path, deprecated DELETE, explicit NoSecurity ([]).
	paths := parsed["paths"].(map[string]any)
	projectsPath := paths["/api/v1/projects"].(map[string]any)
	if projectsPath["get"] == nil || projectsPath["post"] == nil {
		t.Fatalf("expected merged GET and POST on /api/v1/projects")
	}
	healthGet := paths["/api/v1/health"].(map[string]any)["get"].(map[string]any)
	healthSec, ok := healthGet["security"].([]any)
	if !ok || len(healthSec) != 0 {
		t.Fatalf("NoSecurity should serialize as empty array [], got %#v", healthGet["security"])
	}

	// Validation catches invalid specs.
	if err := openapi.NewSpec("   ", "1.0.0").Validate(); !errors.Is(err, openapi.ErrEmptyTitle) {
		t.Fatalf("expected ErrEmptyTitle, got %v", err)
	}
	if err := openapi.NewSpec("My API", "").Validate(); !errors.Is(err, openapi.ErrEmptyVersion) {
		t.Fatalf("expected ErrEmptyVersion, got %v", err)
	}
	badVer := openapi.NewSpec("My API", "1.0.0")
	badVer.OpenAPI = "3.0.3"
	if err := badVer.Validate(); !errors.Is(err, openapi.ErrInvalidVersion) {
		t.Fatalf("expected ErrInvalidVersion, got %v", err)
	}
	if err := openapi.NewSpec("My API", "1.0.0").Get("users", openapi.NewOperation()).Validate(); !errors.Is(err, openapi.ErrInvalidPath) {
		t.Fatalf("expected ErrInvalidPath for missing leading slash, got %v", err)
	}
	if err := openapi.NewSpec("My API", "1.0.0").Get("/users list", openapi.NewOperation()).Validate(); !errors.Is(err, openapi.ErrInvalidPath) {
		t.Fatalf("expected ErrInvalidPath for whitespace path, got %v", err)
	}
	if err := openapi.NewSpec("My API", "1.0.0").AddSecurityScheme("", openapi.BearerSecurityScheme()).Validate(); !errors.Is(err, openapi.ErrEmptySecurityScheme) {
		t.Fatalf("expected ErrEmptySecurityScheme, got %v", err)
	}
	if err := openapi.NewSpec("My API", "1.0.0").AddSecurityScheme("k", openapi.APIKeyHeaderScheme("  ")).Validate(); !errors.Is(err, openapi.ErrInvalidSecurityScheme) {
		t.Fatalf("expected ErrInvalidSecurityScheme, got %v", err)
	}
	if err := openapi.NewSpec("My API", "1.0.0").AddSchema(" ", openapi.StringSchema()).Validate(); !errors.Is(err, openapi.ErrEmptySchemaName) {
		t.Fatalf("expected ErrEmptySchemaName, got %v", err)
	}
	if err := openapi.NewSpec("My API", "1.0.0").AddServer(openapi.NewServer("")).Validate(); !errors.Is(err, openapi.ErrEmptyServerURL) {
		t.Fatalf("expected ErrEmptyServerURL, got %v", err)
	}
}

func TestURLValidationRedactionAndXSSNeutralization(t *testing.T) {
	t.Parallel()

	for _, okURL := range []string{
		openapi.DefaultScalarCDNURL,
		"/assets/scalar.js",
		"/vendor/scalar/api-reference.min.js",
		"https://static.example.com/scalar.js",
	} {
		if _, err := openapi.ValidateScalarScriptURL(okURL); err != nil {
			t.Errorf("expected %q valid, got %v", okURL, err)
		}
	}

	for _, badURL := range []string{
		"javascript:alert(1)",
		"JAVASCRIPT:alert(1)",
		"data:text/javascript,alert(1)",
		"http://cdn.example.com/scalar.js",
		"//evil.example.com/scalar.js",
		"/../secret.js",
		"https://user:pass@cdn.example.com/scalar.js",
		`https://cdn.example.com/scalar.js" onclick="alert(1)`,
		"",
	} {
		if _, err := openapi.ValidateScalarScriptURL(badURL); err == nil {
			t.Errorf("expected %q to be rejected", badURL)
		}
	}

	// Config.String and DocsRenderOptions.String redact secrets/query/nonce.
	cfg := openapi.DefaultConfig()
	cfg.ScalarCDNURL = "https://cdn.example.com/scalar.js?token=secret_query"
	if strings.Contains(cfg.String(), "secret_query") {
		t.Fatalf("Config.String leaked query token: %s", cfg.String())
	}
	opts := openapi.OptionsFromConfig(nil, cfg, "", "super-secret-nonce")
	if strings.Contains(opts.String(), "super-secret-nonce") {
		t.Fatalf("DocsRenderOptions.String leaked nonce: %s", opts.String())
	}

	// XSS & script breakout neutralization.
	maliciousTitle := `</script><script>alert(1)</script>`
	maliciousSubtitle := `<img src=x onerror="alert(2)">`
	maliciousNonce := `abc" onload="alert(3)`

	evilSpec := openapi.NewSpec(maliciousTitle, "1.0.0").
		WithDescription("Line \u2028 para \u2029 <!-- </script><script>evil()</script> -->").
		Get("/api/test", openapi.NewOperation().WithSummary("<b>bold</b> & </script>"))

	renderCfg := openapi.DefaultConfig()
	renderCfg.Subtitle = maliciousSubtitle
	renderCfg.AllowInlineSpec = true

	html := openapi.RenderDocsHTML(evilSpec, renderCfg, maliciousNonce)

	for _, forbidden := range []string{
		"</script><script>",
		"<script>alert(1)</script>",
		"<script>evil()</script>",
		"<img src=x",
		`onload="alert(3)"`,
		"\u2028",
		"\u2029",
	} {
		if strings.Contains(html, forbidden) {
			t.Fatalf("rendered HTML contains unescaped XSS payload %q", forbidden)
		}
	}
	if strings.Count(html, "<script") != 3 || strings.Count(html, "</script>") != 3 {
		t.Fatalf("expected exactly 3 <script> tags, got open=%d close=%d",
			strings.Count(html, "<script"), strings.Count(html, "</script>"))
	}

	// Unsafe scalar URL in direct RenderDocsHTML falls back to default CDN.
	unsafeCfg := openapi.DefaultConfig()
	unsafeCfg.ScalarCDNURL = "javascript:alert(1)"
	safeFallback := openapi.RenderDocsHTML(openapi.NewSpec("Safe", "1.0.0"), unsafeCfg, "")
	if strings.Contains(safeFallback, "javascript:alert(1)") || !strings.Contains(safeFallback, openapi.DefaultScalarCDNURL) {
		t.Fatalf("RenderDocsHTML did not fall back safely on unsafe CDN URL")
	}

	// SafeJSONForScript round-trips cleanly.
	enc, err := openapi.SafeJSONForScript(maliciousTitle)
	if err != nil || strings.ContainsAny(enc, "<>") {
		t.Fatalf("SafeJSONForScript = (%q, %v)", enc, err)
	}
	var dec string
	if err := json.Unmarshal([]byte(enc), &dec); err != nil || dec != maliciousTitle {
		t.Fatalf("SafeJSONForScript roundtrip failed: got %q err=%v", dec, err)
	}
}

func TestLaravelEndpointsScalarHTMLCSPNonceDisabledAndMultiSpec(t *testing.T) {
	t.Parallel()

	// 1. Default endpoints: /api/openapi.json and /api/docs.
	pkg := openapi.New(func(cfg *openapi.Config) {
		cfg.Spec = sampleSpec()
	})
	app := newTestApp(t, pkg, map[string]string{"OPENAPI_ENABLED": "true"}, nil)

	if openapi.From(app.Context(context.Background())) != pkg {
		t.Fatalf("openapi.From did not return registered package")
	}

	specRec := getReq(t, app, "/api/openapi.json")
	if specRec.Code != http.StatusOK {
		t.Fatalf("/api/openapi.json status=%d", specRec.Code)
	}
	if specRec.Header().Get("Content-Type") != "application/json; charset=utf-8" ||
		specRec.Header().Get("X-Content-Type-Options") != "nosniff" ||
		specRec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected spec headers: %v", specRec.Header())
	}
	var specJSON map[string]any
	if err := json.Unmarshal(specRec.Body.Bytes(), &specJSON); err != nil {
		t.Fatalf("invalid spec JSON: %v", err)
	}
	if specJSON["openapi"] != "3.1.0" || specJSON["info"].(map[string]any)["title"] != "Zero To Shipped API" {
		t.Fatalf("unexpected spec JSON: %v", specJSON["info"])
	}

	docsRec := getReq(t, app, "/api/docs")
	if docsRec.Code != http.StatusOK {
		t.Fatalf("/api/docs status=%d", docsRec.Code)
	}
	if docsRec.Header().Get("Content-Type") != "text/html; charset=utf-8" ||
		docsRec.Header().Get("X-Content-Type-Options") != "nosniff" ||
		docsRec.Header().Get("Referrer-Policy") != "same-origin" ||
		docsRec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected docs headers: %v", docsRec.Header())
	}
	html := docsRec.Body.String()
	for _, want := range []string{
		openapi.DefaultScalarCDNURL,
		"/api/openapi.json",
		"Zero To Shipped API",
		"Scalar.createApiReference",
		"prefers-color-scheme: dark",
		`["system", "light", "dark"]`,
		"x-api-key",
		"Bearer",
		"localStorage",
		"onBeforeRequest",
		"persistAuth: true",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("docs HTML missing %q", want)
		}
	}
	if strings.Contains(html, ` onclick=`) || strings.Contains(html, ` style="`) || strings.Contains(html, ` nonce="`) {
		t.Fatalf("docs HTML has unexpected inline event/style or nonce")
	}

	// 2. CSP nonce middleware + self-hosted Scalar script + dark theme + custom header.
	noncePkg := openapi.New(func(cfg *openapi.Config) { cfg.Spec = sampleSpec() })
	nonceApp := newTestApp(t, noncePkg, map[string]string{
		"OPENAPI_ENABLED":        "true",
		"OPENAPI_SCALAR_CDN_URL": "/assets/scalar.js",
		"OPENAPI_DEFAULT_THEME":  "dark",
		"OPENAPI_API_KEY_HEADER": "X-Custom-Key",
		"OPENAPI_STORAGE_PREFIX": "zts-docs",
	}, func(o *laravel.Options) {
		o.Middleware = func(m *laravel.Middleware, _ *config.Config) {
			m.Global.Append(testNonceMiddleware{nonce: "nonce-test-9f8e7d6c"})
		}
	})
	nonceHTML := getReq(t, nonceApp, "/api/docs").Body.String()
	if !strings.Contains(nonceHTML, `<script src="/assets/scalar.js" nonce="nonce-test-9f8e7d6c"></script>`) ||
		!strings.Contains(nonceHTML, `<style nonce="nonce-test-9f8e7d6c">`) ||
		!strings.Contains(nonceHTML, `"defaultTheme":"dark"`) ||
		!strings.Contains(nonceHTML, `"apiKeyHeader":"x-custom-key"`) ||
		!strings.Contains(nonceHTML, `"storagePrefix":"zts-docs"`) {
		t.Fatalf("nonce docs HTML missing expected custom settings")
	}
	if got := strings.Count(nonceHTML, `nonce="nonce-test-9f8e7d6c"`); got != 4 {
		t.Fatalf("nonce count = %d, want 4 (1 style + 3 scripts)", got)
	}

	// 3. Disabled returns 404 on both endpoints.
	disabledApp := newTestApp(t, openapi.New(func(cfg *openapi.Config) { cfg.Spec = sampleSpec() }), map[string]string{
		"OPENAPI_ENABLED": "false",
	}, nil)
	if getReq(t, disabledApp, "/api/openapi.json").Code != http.StatusNotFound ||
		getReq(t, disabledApp, "/api/docs").Code != http.StatusNotFound {
		t.Fatalf("disabled openapi must return 404 on both endpoints")
	}

	// 4. Bad CDN URL fails closed with 500 in HTTP handler without echoing payload.
	badCDNApp := newTestApp(t, openapi.New(func(cfg *openapi.Config) { cfg.Spec = sampleSpec() }), map[string]string{
		"OPENAPI_ENABLED":        "true",
		"OPENAPI_SCALAR_CDN_URL": "javascript:alert(1)",
	}, nil)
	badRec := getReq(t, badCDNApp, "/api/docs")
	if badRec.Code != http.StatusInternalServerError || strings.Contains(badRec.Body.String(), "javascript:alert(1)") {
		t.Fatalf("bad CDN URL: status=%d body=%s", badRec.Code, badRec.Body.String())
	}

	// 5. Dynamic Mutate + APP_NAME fallback + custom paths + multi-spec standalone responses + race safety.
	dynPkg := openapi.New()
	dynApp := newTestApp(t, dynPkg, map[string]string{
		"APP_NAME":          "Dynamic App",
		"OPENAPI_DOCS_PATH": "/reference",
		"OPENAPI_SPEC_PATH": "/reference/schema.json",
		"OPENAPI_SUBTITLE":  "Custom Subtitle",
	}, func(o *laravel.Options) {
		o.Routes.Bare = func(route *routing.Router, _ *config.Config) {
			mobileSpec := openapi.NewSpec("Mobile API", "1.0.0").
				AddSecurityScheme("mobileSession", openapi.BearerSecurityScheme("zts_mob_"))
			route.Get("/api/mobile/openapi.json", func(_ *web.Request) *web.Response {
				return openapi.SpecResponse(mobileSpec)
			})
			route.Get("/api/mobile/docs", func(_ *web.Request) *web.Response {
				mcfg := openapi.DefaultConfig()
				mcfg.SpecPath = "/api/mobile/openapi.json"
				mcfg.Subtitle = "Mobile Reference"
				mcfg.AllowInlineSpec = true
				return openapi.DocsResponse(mobileSpec, mcfg, "")
			})
		}
	})

	// Default paths are 404 when customized.
	if getReq(t, dynApp, "/api/docs").Code != http.StatusNotFound {
		t.Fatalf("old /api/docs should be 404 when overridden")
	}

	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(2)
		go func(idx int) {
			defer wg.Done()
			dynPkg.Mutate(func(s *openapi.Spec) {
				s.Get("/api/v1/ping", openapi.NewOperation().WithSummary("Ping"))
			})
		}(i)
		go func() {
			defer wg.Done()
			r := getReq(t, dynApp, "/reference/schema.json")
			if r.Code != http.StatusOK {
				t.Errorf("concurrent spec fetch status=%d", r.Code)
			}
		}()
	}
	wg.Wait()

	refDocs := getReq(t, dynApp, "/reference")
	if refDocs.Code != http.StatusOK || !strings.Contains(refDocs.Body.String(), "<title>Dynamic App</title>") || !strings.Contains(refDocs.Body.String(), "Custom Subtitle") {
		t.Fatalf("custom /reference docs: status=%d", refDocs.Code)
	}

	// Secondary mobile spec & inline docs.
	mobDocs := getReq(t, dynApp, "/api/mobile/docs")
	if mobDocs.Code != http.StatusOK || !strings.Contains(mobDocs.Body.String(), `"bearerFormat":"zts_mob_"`) {
		t.Fatalf("mobile inline docs failed: status=%d", mobDocs.Code)
	}
}

func TestClonePreservesLargeIntsAndIsolatesUnserializableSpecs(t *testing.T) {
	t.Parallel()

	const bigID int64 = 9007199254740993
	spec := openapi.NewSpec("Exact Int API", "1.0.0").
		AddSchema("Event", openapi.IntegerFormatSchema("int64").WithExample(bigID).WithDefault(bigID))

	svc := openapi.New()
	svc.SetSpec(spec)
	raw, err := svc.Spec().ToJSON()
	if err != nil {
		t.Fatalf("ToJSON: %v", err)
	}
	if !strings.Contains(string(raw), "9007199254740993") {
		t.Fatalf("large int64 rounded during Clone: %s", string(raw))
	}

	// Unserializable math.NaN() must still deep-clone without aliasing mutable maps/schemas.
	nanSpec := openapi.NewSpec("NaN API", "1.0.0").
		AddSchema("Metric", openapi.NumberSchema().WithDescription("orig").WithExample(math.NaN()))
	svc.SetSpec(nanSpec)
	nanSpec.Components.Schemas["Metric"].Description = "mutated-original"

	snap := svc.Spec()
	if snap.Components.Schemas["Metric"].Description != "orig" {
		t.Fatalf("Clone fell back to shallow copy: description=%q, want orig", snap.Components.Schemas["Metric"].Description)
	}
	snap.Components.Schemas["Metric"].Description = "mutated-snapshot"
	if svc.Spec().Components.Schemas["Metric"].Description != "orig" {
		t.Fatalf("Snapshot mutation leaked back into Service spec")
	}
}

func TestNullableEnumAndStructLiteralMarshaling(t *testing.T) {
	t.Parallel()

	nullableEnum := openapi.EnumStringsSchema("active", "archived").Nullable()
	raw, err := json.Marshal(nullableEnum)
	if err != nil {
		t.Fatalf("marshal nullable enum: %v", err)
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	anyOf, ok := obj["anyOf"].([]any)
	if !ok || len(anyOf) != 2 {
		t.Fatalf("nullable enum should wrap in anyOf, got %s", string(raw))
	}
	// Double nullable on enum must be idempotent.
	dblRaw, _ := json.Marshal(nullableEnum.Nullable())
	if string(dblRaw) != string(raw) {
		t.Fatalf("double nullable enum not idempotent: %s vs %s", string(dblRaw), string(raw))
	}

	// Struct literal Operation and RequestBody must emit {} not null for required maps.
	litSpec := openapi.NewSpec("Literal API", "1.0.0").
		Post("/raw", (&openapi.Operation{Summary: "Raw"}).WithRequestBody(&openapi.RequestBody{Description: "Body"}))
	litJSON, err := litSpec.ToJSON()
	if err != nil {
		t.Fatalf("ToJSON literal spec: %v", err)
	}
	if strings.Contains(string(litJSON), `"responses":null`) || strings.Contains(string(litJSON), `"content":null`) {
		t.Fatalf("struct literals marshaled null maps: %s", string(litJSON))
	}
}

func TestInlineSpecErrorPreservesConfigNoErrorEchoIntegrityAndPreRegisterMutate(t *testing.T) {
	t.Parallel()

	badInline := openapi.NewSpec("Billing API", "1.0.0").
		AddSchema("Bad", openapi.NumberSchema().WithExample(math.NaN()))
	cfg := openapi.DefaultConfig()
	cfg.AllowInlineSpec = true
	cfg.SpecPath = "/billing/openapi.json"
	cfg.APIKeyHeader = "x-billing-key"
	cfg.StoragePrefix = "billing"
	cfg.DefaultTheme = openapi.ThemeDark
	cfg.ScalarIntegrity = "sha384-abc123DEF+/"

	// Non-strict RenderDocsHTML drops only inlineSpec and keeps validated SpecURL/header/prefix/theme.
	rendered := openapi.RenderDocsHTML(badInline, cfg, "")
	for _, want := range []string{
		`"specUrl":"/billing/openapi.json"`,
		`"inlineSpec":null`,
		`"apiKeyHeader":"x-billing-key"`,
		`"storagePrefix":"billing"`,
		`"defaultTheme":"dark"`,
		`integrity="sha384-abc123DEF+/" crossorigin="anonymous"`,
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("RenderDocsHTML missing %q on inlineSpec serialization fallback", want)
		}
	}

	// Strict TryRenderDocsHTML and DocsResponse fail cleanly on unserializable inlineSpec.
	if _, err := openapi.TryRenderDocsHTML(badInline, cfg, "", ""); err == nil {
		t.Fatal("expected TryRenderDocsHTML to fail on unserializable inlineSpec")
	}
	errResp := openapi.DocsResponse(badInline, cfg, "")
	if errResp.Status != http.StatusInternalServerError {
		t.Fatalf("DocsResponse status = %d, want 500", errResp.Status)
	}

	// Invalid config values must NOT be echoed in HTTP 500 bodies.
	leakApp := newTestApp(t, openapi.New(func(c *openapi.Config) { c.Spec = sampleSpec() }), map[string]string{
		"OPENAPI_ENABLED":        "true",
		"OPENAPI_API_KEY_HEADER": "X Secret Header",
	}, nil)
	leakRec := getReq(t, leakApp, "/api/docs")
	if leakRec.Code != http.StatusInternalServerError || strings.Contains(leakRec.Body.String(), "X Secret Header") {
		t.Fatalf("500 response leaked config header: status=%d body=%s", leakRec.Code, leakRec.Body.String())
	}

	// Invalid SRI integrity must be rejected.
	if _, err := openapi.ValidateIntegrity(`sha384-abc" onclick="alert(1)`); err == nil {
		t.Fatal("expected invalid SRI integrity to be rejected")
	}

	// Mutate called between New(with Config.Spec) and Register must survive boot.
	preSvc := openapi.New(func(c *openapi.Config) {
		c.Spec = openapi.NewSpec("Base API", "1.0.0")
	})
	preSvc.Mutate(func(s *openapi.Spec) {
		s.Get("/api/v1/extra", openapi.NewOperation().WithSummary("Extra"))
	})
	preApp := newTestApp(t, preSvc, map[string]string{"OPENAPI_ENABLED": "true"}, nil)
	preRec := getReq(t, preApp, "/api/openapi.json")
	if preRec.Code != http.StatusOK || !strings.Contains(preRec.Body.String(), "/api/v1/extra") {
		t.Fatalf("Register overwrote pre-boot Mutate changes: status=%d body=%s", preRec.Code, preRec.Body.String())
	}
}

func TestMutateDeadlockFreeAndIsolated(t *testing.T) {
	t.Parallel()

	svc := openapi.New(func(c *openapi.Config) {
		c.Subtitle = "Sub From Config"
	})

	done := make(chan struct{})
	var retainedSpec *openapi.Spec
	externalSchema := openapi.StringSchema().WithDescription("initial")

	go func() {
		defer close(done)
		svc.Mutate(func(spec *openapi.Spec) {
			retainedSpec = spec
			_ = svc.Spec()
			spec.WithSummary(svc.Config().Subtitle)
			spec.AddSchema("External", externalSchema)
		})
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Mutate deadlocked when callback read Config()/Spec()")
	}

	// Mutating caller-owned schema or retained callback spec must not affect active spec.
	externalSchema.WithDescription("mutated-external")
	retainedSpec.WithSummary("mutated-retained")

	got := svc.Spec()
	if got.Info.Summary != "Sub From Config" {
		t.Fatalf("retained spec mutation leaked: summary=%q", got.Info.Summary)
	}
	if got.Components.Schemas["External"].Description != "initial" {
		t.Fatalf("external schema mutation leaked: desc=%q", got.Components.Schemas["External"].Description)
	}
}

func TestCloneDeepIsolationOverlappingSlicesAndTypedNils(t *testing.T) {
	t.Parallel()

	type nestedExample struct {
		Labels []string          `json:"labels"`
		Meta   map[string]string `json:"meta"`
	}
	type cyclicNode struct {
		Name string
		Next *cyclicNode
	}

	ptrEx := &nestedExample{
		Labels: []string{"original"},
		Meta:   map[string]string{"k": "v"},
	}
	arrEx := [1]map[string]string{{"a": "b"}}
	node := &cyclicNode{Name: "root"}
	node.Next = node

	backing := []any{"first", "second"}
	var nilMap map[string]any
	var nilSlice []any

	spec := openapi.NewSpec("Clone API", "1.0.0").
		AddSchema("PtrStruct", openapi.StringSchema().WithExample(ptrEx).WithDefault(arrEx)).
		AddSchema("Cyclic", openapi.StringSchema().WithExample(node)).
		AddSchema("Overlap", &openapi.Schema{
			Type:    "array",
			Default: backing[:1],
			Example: backing[:2],
		}).
		AddSchema("TypedNil", &openapi.Schema{
			Type:    "object",
			Default: nilMap,
			Example: nilSlice,
		})

	origTypedNilJSON, err := json.Marshal(spec.Components.Schemas["TypedNil"])
	if err != nil {
		t.Fatalf("marshal orig typed nil: %v", err)
	}

	svc := openapi.New()
	svc.SetSpec(spec)

	// Mutate caller-owned nested structures.
	ptrEx.Labels[0] = "changed"
	ptrEx.Meta["k"] = "changed"
	arrEx[0]["a"] = "changed"
	node.Name = "changed"
	backing[0] = "changed"

	cloned := svc.Spec()
	gotPtr := cloned.Components.Schemas["PtrStruct"].Example.(*nestedExample)
	if gotPtr.Labels[0] != "original" || gotPtr.Meta["k"] != "v" {
		t.Fatalf("pointer/struct mutation leaked: %+v", gotPtr)
	}
	gotArr := cloned.Components.Schemas["PtrStruct"].Default.([1]map[string]string)
	if gotArr[0]["a"] != "b" {
		t.Fatalf("array map mutation leaked: %+v", gotArr)
	}
	gotNode := cloned.Components.Schemas["Cyclic"].Example.(*cyclicNode)
	if gotNode.Name != "root" || gotNode.Next != gotNode {
		t.Fatalf("cyclic pointer clone broken: %+v", gotNode)
	}

	gotDef := cloned.Components.Schemas["Overlap"].Default.([]any)
	gotEx := cloned.Components.Schemas["Overlap"].Example.([]any)
	if len(gotDef) != 1 || len(gotEx) != 2 || gotDef[0] != "first" || gotEx[1] != "second" {
		t.Fatalf("overlapping slices corrupted: default=%v example=%v", gotDef, gotEx)
	}

	clonedTypedNilJSON, err := json.Marshal(cloned.Components.Schemas["TypedNil"])
	if err != nil {
		t.Fatalf("marshal cloned typed nil: %v", err)
	}
	if string(clonedTypedNilJSON) != string(origTypedNilJSON) {
		t.Fatalf("typed nil JSON changed across Clone: orig=%s cloned=%s", origTypedNilJSON, clonedTypedNilJSON)
	}
}

func TestEnvDependentConfigSpecAndDistinctRouteValidation(t *testing.T) {
	t.Parallel()

	// Env-dependent Config.Spec should rebuild on Register when no runtime override occurred.
	svc := openapi.New(func(c *openapi.Config) {
		c.Spec = openapi.NewSpec(c.ResolveTitle("", ""), "1.0.0")
	})
	app := newTestApp(t, svc, map[string]string{
		"OPENAPI_ENABLED": "true",
		"OPENAPI_TITLE":   "Production API",
	}, nil)

	rec := getReq(t, app, "/api/openapi.json")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"title":"Production API"`) {
		t.Fatalf("expected env-derived spec title Production API, got status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Route validation rejects query strings, fragments, and single-dot segments.
	for _, bad := range []string{"/reference?format=json", "/reference#schema", "/api/./reference"} {
		if _, err := openapi.ValidateRoutePath(bad, "OPENAPI_DOCS_PATH"); err == nil {
			t.Errorf("expected ValidateRoutePath(%q) to fail", bad)
		}
	}

	// Identical or trailing-slash-equivalent docs/spec paths must be rejected.
	cfg := openapi.DefaultConfig()
	cfg.DocsPath = "/reference"
	cfg.SpecPath = "/reference/"
	if err := cfg.Validate(); !errors.Is(err, openapi.ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for colliding docs/spec paths, got %v", err)
	}
}

func TestSpecValidationVersionsMethodsPathParamsAndNullableCombinators(t *testing.T) {
	t.Parallel()

	// Strict OpenAPI 3.1.x version check.
	for _, badVer := range []string{"3.1.", "3.1.invalid", "3.1.0.42", " 3.1.0 ", "3.1.01"} {
		s := openapi.NewSpec("API", "1.0.0")
		s.OpenAPI = badVer
		if err := s.Validate(); !errors.Is(err, openapi.ErrInvalidVersion) {
			t.Errorf("expected ErrInvalidVersion for %q, got %v", badVer, err)
		}
	}
	for _, okVer := range []string{"3.1.0", "3.1.1", "3.1.12"} {
		s := openapi.NewSpec("API", "1.0.0")
		s.OpenAPI = okVer
		if err := s.Validate(); err != nil {
			t.Errorf("expected version %q valid, got %v", okVer, err)
		}
	}

	// Standard net/http uppercase method constants work; unsupported method does not create empty path.
	s := openapi.NewSpec("API", "1.0.0").
		AddOperation(http.MethodGet, "/users", openapi.NewOperation().AddStatusResponse(200, openapi.NewResponse("OK"))).
		AddOperation("INVALID", "/ghost", openapi.NewOperation().AddStatusResponse(200, openapi.NewResponse("OK")))
	if s.Paths["/users"] == nil || s.Paths["/users"].Get == nil {
		t.Fatalf("expected http.MethodGet operation to be registered")
	}
	if _, exists := s.Paths["/ghost"]; exists {
		t.Fatalf("unsupported HTTP method should not create empty path entry")
	}

	// PathItem.Merge deduplicates parameters by (name, in).
	p1 := openapi.NewPathItem().
		AddParameter(openapi.PathParam("id", openapi.StringSchema()).WithDescription("v1")).
		WithGet(openapi.NewOperation().AddStatusResponse(200, openapi.NewResponse("OK")))
	p2 := openapi.NewPathItem().
		AddParameter(openapi.PathParam("id", openapi.StringSchema()).WithDescription("v2")).
		WithPost(openapi.NewOperation().AddStatusResponse(201, openapi.NewResponse("Created")))
	mergedSpec := openapi.NewSpec("API", "1.0.0").
		AddPath("/users/{id}", p1).
		AddPath("/users/{id}", p2)
	if len(mergedSpec.Paths["/users/{id}"].Parameters) != 1 ||
		mergedSpec.Paths["/users/{id}"].Parameters[0].Description != "v2" {
		t.Fatalf("expected deduplicated parameter on merge, got %+v", mergedSpec.Paths["/users/{id}"].Parameters)
	}
	if err := mergedSpec.Validate(); err != nil {
		t.Fatalf("expected merged spec valid, got %v", err)
	}

	// Operation validation: empty responses, nil response, invalid response key, optional path param, missing template param.
	if err := openapi.NewSpec("API", "1.0.0").Get("/empty", openapi.NewOperation()).Validate(); err == nil {
		t.Fatal("expected error for empty operation responses")
	}
	if err := openapi.NewSpec("API", "1.0.0").Get("/nilresp", openapi.NewOperation().AddResponse("200", nil)).Validate(); err == nil {
		t.Fatal("expected error for nil response entry")
	}
	if err := openapi.NewSpec("API", "1.0.0").Get("/badcode", openapi.NewOperation().AddResponse("999", openapi.NewResponse("Bad"))).Validate(); err == nil {
		t.Fatal("expected error for invalid response key 999")
	}
	if err := openapi.NewSpec("API", "1.0.0").Get("/okrange", openapi.NewOperation().AddResponse("2XX", openapi.NewResponse("OK")).AddResponse("default", openapi.NewResponse("Err"))).Validate(); err != nil {
		t.Fatalf("expected 2XX + default valid, got %v", err)
	}
	if err := openapi.NewSpec("API", "1.0.0").Get("/users/{id}", openapi.NewOperation().AddStatusResponse(200, openapi.NewResponse("OK"))).Validate(); err == nil {
		t.Fatal("expected error for missing template path parameter")
	}
	if err := openapi.NewSpec("API", "1.0.0").Get("/users/{id}", openapi.NewOperation().
		AddParameter(openapi.PathParam("id", openapi.StringSchema()).WithRequired(false)).
		AddStatusResponse(200, openapi.NewResponse("OK"))).Validate(); err == nil {
		t.Fatal("expected error for optional path parameter")
	}

	// NullableSchema with enum containing nil AND allOf must wrap in anyOf.
	combined := (&openapi.Schema{
		Type:  "string",
		Enum:  []any{"active", nil},
		AllOf: []*openapi.Schema{openapi.StringSchema()},
	}).Nullable()
	if len(combined.AnyOf) != 2 {
		t.Fatalf("expected NullableSchema with enum+allOf to wrap in anyOf, got %+v", combined)
	}

	// In-memory theme state helper present in rendered docs HTML.
	docsHTML := openapi.RenderDocsHTML(openapi.NewSpec("Theme API", "1.0.0"), openapi.DefaultConfig(), "")
	if !strings.Contains(docsHTML, "setThemePreference") {
		t.Fatal("expected rendered docs HTML to maintain in-memory theme state via setThemePreference")
	}
}
