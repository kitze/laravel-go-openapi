package openapi

import (
	"context"
	"fmt"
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

	writeMu        sync.Mutex
	mu             sync.RWMutex
	cfg            Config
	appName        string
	spec           *Spec
	hasConfigSpec  bool
	hasRuntimeSpec bool
}

// New creates a new openapi Service and laravel.Package.
func New(configure ...func(*Config)) *Service {
	s := &Service{configure: configure}
	s.applyConfig(DefaultConfig(), "")
	return s
}

func (s *Service) applyConfig(base Config, appName string) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	cfg := base
	for _, fn := range s.configure {
		if fn != nil {
			fn(&cfg)
		}
	}

	var clonedSpec *Spec
	if cfg.Spec != nil {
		clonedSpec = cfg.Spec.Clone()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.cfg = cfg
	s.appName = strings.TrimSpace(appName)

	if !s.hasRuntimeSpec {
		if clonedSpec != nil {
			s.spec = clonedSpec
			s.hasConfigSpec = true
		} else if !s.hasConfigSpec {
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
	if specPath == docsPath {
		return fmt.Errorf("%w: docs and spec paths must be distinct", ErrInvalidConfig)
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
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	var next *Spec
	if spec == nil {
		next = NewSpec("API", "1.0.0")
	} else {
		next = spec.Clone()
	}

	s.mu.Lock()
	s.spec = next
	s.hasRuntimeSpec = true
	s.mu.Unlock()
}

// Mutate serializes mutations, runs fn on a detached clone of the active Spec so
// callbacks can safely read Service state (Config/Spec), and publishes an isolated clone.
func (s *Service) Mutate(fn func(spec *Spec)) {
	if fn == nil {
		return
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	s.mu.RLock()
	var working *Spec
	if s.spec == nil {
		working = NewSpec("API", "1.0.0")
	} else {
		working = s.spec.Clone()
	}
	s.mu.RUnlock()

	fn(working)
	published := working.Clone()

	s.mu.Lock()
	s.spec = published
	s.hasRuntimeSpec = true
	s.mu.Unlock()
}

func (s *Service) handleSpec(_ *web.Request) *web.Response {
	s.mu.RLock()
	if !s.cfg.Enabled {
		s.mu.RUnlock()
		return web.Abort(http.StatusNotFound)
	}
	spec := s.spec.Clone()
	s.mu.RUnlock()

	return SpecResponse(spec)
}

func (s *Service) handleDocs(r *web.Request) *web.Response {
	s.mu.RLock()
	if !s.cfg.Enabled {
		s.mu.RUnlock()
		return web.Abort(http.StatusNotFound)
	}
	cfg := s.cfg
	appName := s.appName
	var spec *Spec
	if s.spec != nil {
		if cfg.AllowInlineSpec {
			spec = s.spec.Clone()
		} else {
			spec = &Spec{Info: Info{Title: s.spec.Info.Title}}
		}
	}
	s.mu.RUnlock()

	nonce := CSPNonceFromContext(r)
	opts, err := TryOptionsFromConfig(spec, cfg, appName, nonce)
	if err != nil {
		return web.Abort(http.StatusInternalServerError)
	}
	return DocsResponseWithOptions(opts)
}

// SpecResponse builds a 200 OK JSON *web.Response for any OpenAPI Spec,
// enabling applications to mount multiple independent OpenAPI documents.
func SpecResponse(spec *Spec) *web.Response {
	if spec == nil {
		return web.Abort(http.StatusInternalServerError)
	}
	raw, err := spec.ToJSON()
	if err != nil {
		return web.Abort(http.StatusInternalServerError)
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
		return web.Abort(http.StatusInternalServerError)
	}
	return DocsResponseWithOptions(opts)
}

// DocsResponseWithOptions builds a 200 OK HTML *web.Response directly from DocsRenderOptions.
func DocsResponseWithOptions(opts DocsRenderOptions) *web.Response {
	if err := opts.Validate(); err != nil {
		return web.Abort(http.StatusInternalServerError)
	}
	htmlDoc, err := renderDocsHTMLStrict(opts)
	if err != nil {
		return web.Abort(http.StatusInternalServerError)
	}
	return web.HTML(htmlDoc).
		WithHeader("Content-Type", "text/html; charset=utf-8").
		WithHeader("X-Content-Type-Options", "nosniff").
		WithHeader("Referrer-Policy", "same-origin").
		WithHeader("Cache-Control", "no-store")
}
