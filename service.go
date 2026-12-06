package openapi

import (
	"context"
	"net/http"
	"strings"
	"sync"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// Service holds the application's active OpenAPI 3.1 Spec and mounts the
// JSON spec endpoint (/api/openapi.json) and interactive Scalar docs UI (/api/docs).
// It implements laravel.Package and is safe for concurrent use.
type Service struct {
	configure []func(*Config)

	mu             sync.RWMutex
	cfg            Config
	appName        string
	spec           *Spec
	hasExplicitSpec bool
}

// New creates a new openapi Service and laravel.Package.
func New(configure ...func(*Config)) *Service {
	s := &Service{configure: configure}
	s.applyConfig(DefaultConfig(), "")
	return s
}

func (s *Service) applyConfig(base Config, appName string) {
	cfg := base
	for _, fn := range s.configure {
		if fn != nil {
			fn(&cfg)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.cfg = cfg
	s.appName = strings.TrimSpace(appName)

	if cfg.Spec != nil {
		s.spec = cfg.Spec.Clone()
		s.hasExplicitSpec = true
	} else if !s.hasExplicitSpec {
		title := s.appName
		if title == "" {
			title = "API"
		}
		if s.spec == nil {
			s.spec = NewSpec(title, "1.0.0")
		} else if s.spec.Info.Title == "API" && title != "API" {
			s.spec.Info.Title = title
		}
	}
}

// Register installs the openapi Service and mounts GET SpecPath and GET DocsPath.
func (s *Service) Register(app *laravel.Registrar) error {
	var appName string
	if appCfg := app.Config(); appCfg != nil {
		appName = appCfg.App.Name
	}
	s.applyConfig(configFromEnv(app.Env()), appName)

	cfg := s.Config()

	specPath, err := ValidateRoutePath(cfg.SpecPath, "OPENAPI_SPEC_PATH")
	if err != nil {
		return err
	}
	docsPath, err := ValidateRoutePath(cfg.DocsPath, "OPENAPI_DOCS_PATH")
	if err != nil {
		return err
	}

	app.Services(s)

	app.Bare(func(route *routing.Router, _ *config.Config) {
		route.Get(specPath, s.handleSpec).Name("openapi.spec")
		route.Get(docsPath, s.handleDocs).Name("openapi.docs")
	})

	return nil
}

// From returns the openapi Service registered on ctx's Laravel application.
func From(ctx context.Context) *Service {
	return laravel.ServicesOf[*Service](ctx)
}

// Config returns a copy of the active Config (excluding Spec pointer mutation).
func (s *Service) Config() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := s.cfg
	cp.Spec = nil
	return cp
}

// Spec returns a deep-cloned snapshot of the active OpenAPI 3.1 specification.
func (s *Service) Spec() *Spec {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.spec.Clone()
}

// SetSpec replaces the active OpenAPI 3.1 specification.
func (s *Service) SetSpec(spec *Spec) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if spec == nil {
		s.spec = NewSpec("API", "1.0.0")
	} else {
		s.spec = spec.Clone()
	}
	s.hasExplicitSpec = true
}

// Mutate acquires a write lock and passes the active Spec to fn for in-place updates.
func (s *Service) Mutate(fn func(spec *Spec)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.spec == nil {
		s.spec = NewSpec("API", "1.0.0")
	}
	fn(s.spec)
	s.hasExplicitSpec = true
}

func (s *Service) handleSpec(_ *web.Request) *web.Response {
	s.mu.RLock()
	enabled := s.cfg.Enabled
	spec := s.spec.Clone()
	s.mu.RUnlock()

	if !enabled {
		return web.Abort(http.StatusNotFound)
	}
	return SpecResponse(spec)
}

func (s *Service) handleDocs(r *web.Request) *web.Response {
	s.mu.RLock()
	cfg := s.cfg
	appName := s.appName
	spec := s.spec.Clone()
	s.mu.RUnlock()

	if !cfg.Enabled {
		return web.Abort(http.StatusNotFound)
	}

	nonce := CSPNonceFromContext(r)
	opts, err := TryOptionsFromConfig(spec, cfg, appName, nonce)
	if err != nil {
		return web.Abortf(http.StatusInternalServerError, "%s", err.Error())
	}
	return DocsResponseWithOptions(opts)
}

// SpecResponse builds a 200 OK JSON *web.Response for any OpenAPI Spec,
// enabling applications to mount multiple independent OpenAPI documents.
func SpecResponse(spec *Spec) *web.Response {
	if spec == nil {
		return web.Abortf(http.StatusInternalServerError, "OpenAPI spec is nil")
	}
	raw, err := spec.ToJSON()
	if err != nil {
		return web.Abortf(http.StatusInternalServerError, "Failed to serialize OpenAPI spec: %v", err)
	}
	res := &web.Response{
		Status: http.StatusOK,
		Header: make(http.Header),
		Body:   raw,
	}
	res.Header.Set("Content-Type", "application/json; charset=utf-8")
	res.Header.Set("X-Content-Type-Options", "nosniff")
	res.Header.Set("Cache-Control", "no-store")
	return res
}

// DocsResponse builds a 200 OK HTML *web.Response rendering the Scalar UI page.
// Returns 404 when cfg.Enabled is false, and fails closed (500) on invalid URLs/headers.
func DocsResponse(spec *Spec, cfg Config, nonce string) *web.Response {
	if !cfg.Enabled {
		return web.Abort(http.StatusNotFound)
	}
	opts, err := TryOptionsFromConfig(spec, cfg, "", nonce)
	if err != nil {
		return web.Abortf(http.StatusInternalServerError, "%s", err.Error())
	}
	return DocsResponseWithOptions(opts)
}

// DocsResponseWithOptions builds a 200 OK HTML *web.Response directly from DocsRenderOptions.
func DocsResponseWithOptions(opts DocsRenderOptions) *web.Response {
	if err := opts.Validate(); err != nil {
		return web.Abortf(http.StatusInternalServerError, "%s", err.Error())
	}
	htmlDoc := RenderDocsHTMLWithOptions(opts)
	return web.HTML(htmlDoc).
		WithHeader("Content-Type", "text/html; charset=utf-8").
		WithHeader("X-Content-Type-Options", "nosniff").
		WithHeader("Referrer-Policy", "same-origin").
		WithHeader("Cache-Control", "no-store")
}
