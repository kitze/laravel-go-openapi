package openapi

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	// OpenAPIVersion is the OpenAPI Specification version emitted by Spec.
	OpenAPIVersion = "3.1.0"

	// ApplicationJSON is the default media type used by JSON request/response helpers.
	ApplicationJSON = "application/json"
)

// SecurityRequirement maps a security scheme name to required OAuth2/OpenID scopes.
type SecurityRequirement map[string][]string

// HTTPMethod represents a supported HTTP method on an OpenAPI PathItem.
type HTTPMethod string

const (
	MethodGet     HTTPMethod = "get"
	MethodPost    HTTPMethod = "post"
	MethodPut     HTTPMethod = "put"
	MethodPatch   HTTPMethod = "patch"
	MethodDelete  HTTPMethod = "delete"
	MethodHead    HTTPMethod = "head"
	MethodOptions HTTPMethod = "options"
)

// Spec is the root OpenAPI 3.1.0 specification document.
type Spec struct {
	OpenAPI    string                `json:"openapi"`
	Info       Info                  `json:"info"`
	Servers    []Server              `json:"servers,omitempty"`
	Tags       []Tag                 `json:"tags,omitempty"`
	Paths      map[string]*PathItem  `json:"paths"`
	Components *Components           `json:"components,omitempty"`
	Security   []SecurityRequirement `json:"security,omitempty"`
}

// NewSpec creates a new OpenAPI 3.1.0 specification with the given title and version.
func NewSpec(title, version string) *Spec {
	return &Spec{
		OpenAPI: OpenAPIVersion,
		Info:    Info{Title: title, Version: version},
		Paths:   map[string]*PathItem{},
	}
}

func (s *Spec) ensureComponents() *Components {
	if s.Components == nil {
		s.Components = &Components{}
	}
	return s.Components
}

func (s *Spec) ensurePaths() {
	if s.Paths == nil {
		s.Paths = map[string]*PathItem{}
	}
}

// WithSummary sets info.summary.
func (s *Spec) WithSummary(summary string) *Spec {
	s.Info.Summary = summary
	return s
}

// WithDescription sets info.description.
func (s *Spec) WithDescription(desc string) *Spec {
	s.Info.Description = desc
	return s
}

// WithTermsOfService sets info.termsOfService.
func (s *Spec) WithTermsOfService(url string) *Spec {
	s.Info.TermsOfService = url
	return s
}

// WithContact sets info.contact.
func (s *Spec) WithContact(contact Contact) *Spec {
	s.Info.Contact = &contact
	return s
}

// WithLicense sets info.license.
func (s *Spec) WithLicense(license License) *Spec {
	s.Info.License = &license
	return s
}

// AddServer appends a Server entry.
func (s *Spec) AddServer(server Server) *Spec {
	s.Servers = append(s.Servers, server)
	return s
}

// AddTag appends a Tag entry.
func (s *Spec) AddTag(tag Tag) *Spec {
	s.Tags = append(s.Tags, tag)
	return s
}

// AddPath inserts or merges a PathItem at path.
func (s *Spec) AddPath(path string, item *PathItem) *Spec {
	s.ensurePaths()
	if item == nil {
		return s
	}
	if existing, ok := s.Paths[path]; ok && existing != nil {
		existing.Merge(item)
	} else {
		cp := *item
		s.Paths[path] = &cp
	}
	return s
}

// AddOperation attaches an Operation for method and path, preserving existing operations on path.
func (s *Spec) AddOperation(method HTTPMethod, path string, op *Operation) *Spec {
	s.ensurePaths()
	item := s.Paths[path]
	if item == nil {
		item = NewPathItem()
		s.Paths[path] = item
	}
	item.SetOperation(method, op)
	return s
}

// Get registers a GET operation at path.
func (s *Spec) Get(path string, op *Operation) *Spec { return s.AddOperation(MethodGet, path, op) }

// Post registers a POST operation at path.
func (s *Spec) Post(path string, op *Operation) *Spec { return s.AddOperation(MethodPost, path, op) }

// Put registers a PUT operation at path.
func (s *Spec) Put(path string, op *Operation) *Spec { return s.AddOperation(MethodPut, path, op) }

// Patch registers a PATCH operation at path.
func (s *Spec) Patch(path string, op *Operation) *Spec { return s.AddOperation(MethodPatch, path, op) }

// Delete registers a DELETE operation at path.
func (s *Spec) Delete(path string, op *Operation) *Spec {
	return s.AddOperation(MethodDelete, path, op)
}

// Head registers a HEAD operation at path.
func (s *Spec) Head(path string, op *Operation) *Spec { return s.AddOperation(MethodHead, path, op) }

// Options registers an OPTIONS operation at path.
func (s *Spec) Options(path string, op *Operation) *Spec {
	return s.AddOperation(MethodOptions, path, op)
}

// AddSchema registers a reusable schema under components.schemas.
func (s *Spec) AddSchema(name string, schema *Schema) *Spec {
	comp := s.ensureComponents()
	if comp.Schemas == nil {
		comp.Schemas = map[string]*Schema{}
	}
	comp.Schemas[name] = schema
	return s
}

// AddSecurityScheme registers a reusable security scheme under components.securitySchemes.
func (s *Spec) AddSecurityScheme(name string, scheme SecurityScheme) *Spec {
	comp := s.ensureComponents()
	if comp.SecuritySchemes == nil {
		comp.SecuritySchemes = map[string]SecurityScheme{}
	}
	comp.SecuritySchemes[name] = scheme
	return s
}

// AddSecurity appends a global security requirement to spec.security.
func (s *Spec) AddSecurity(schemeName string, scopes ...string) *Spec {
	sc := slices.Clone(scopes)
	if sc == nil {
		sc = []string{}
	}
	s.Security = append(s.Security, SecurityRequirement{schemeName: sc})
	return s
}

// Validate verifies structural invariants of this OpenAPI 3.1 specification.
func (s *Spec) Validate() error {
	if !strings.HasPrefix(strings.TrimSpace(s.OpenAPI), "3.1.") {
		return fmt.Errorf("%w: got %q", ErrInvalidVersion, s.OpenAPI)
	}
	if strings.TrimSpace(s.Info.Title) == "" {
		return ErrEmptyTitle
	}
	if strings.TrimSpace(s.Info.Version) == "" {
		return ErrEmptyVersion
	}
	for _, srv := range s.Servers {
		if strings.TrimSpace(srv.URL) == "" {
			return ErrEmptyServerURL
		}
	}
	for p := range s.Paths {
		if !strings.HasPrefix(p, "/") {
			return fmt.Errorf("%w: %q must start with '/'", ErrInvalidPath, p)
		}
		for i := 0; i < len(p); i++ {
			if p[i] <= 0x20 || p[i] >= 0x7f {
				return fmt.Errorf("%w: %q contains whitespace or control characters", ErrInvalidPath, p)
			}
		}
	}
	if s.Components != nil {
		for name := range s.Components.Schemas {
			if strings.TrimSpace(name) == "" {
				return ErrEmptySchemaName
			}
		}
		for name, scheme := range s.Components.SecuritySchemes {
			if strings.TrimSpace(name) == "" {
				return ErrEmptySecurityScheme
			}
			switch scheme.Type {
			case "http":
				if strings.TrimSpace(scheme.Scheme) == "" {
					return fmt.Errorf("%w: %q HTTP scheme must not be empty", ErrInvalidSecurityScheme, name)
				}
			case "apiKey":
				if strings.TrimSpace(scheme.Name) == "" || scheme.In == "" {
					return fmt.Errorf("%w: %q apiKey name and in must not be empty", ErrInvalidSecurityScheme, name)
				}
			case "openIdConnect":
				if strings.TrimSpace(scheme.OpenIDConnectURL) == "" {
					return fmt.Errorf("%w: %q openIdConnectUrl must not be empty", ErrInvalidSecurityScheme, name)
				}
			case "oauth2":
				if scheme.Flows == nil {
					return fmt.Errorf("%w: %q oauth2 flows must not be nil", ErrInvalidSecurityScheme, name)
				}
			default:
				return fmt.Errorf("%w: %q unsupported security scheme type %q", ErrInvalidSecurityScheme, name, scheme.Type)
			}
		}
	}
	return nil
}

// MarshalJSON omits an empty Components object cleanly while always emitting "paths".
func (s Spec) MarshalJSON() ([]byte, error) {
	type alias Spec
	cp := alias(s)
	if cp.Paths == nil {
		cp.Paths = map[string]*PathItem{}
	}
	if cp.Components != nil && cp.Components.IsEmpty() {
		cp.Components = nil
	}
	return json.Marshal(cp)
}

// ToJSON serializes the specification to compact JSON bytes.
func (s *Spec) ToJSON() ([]byte, error) {
	return json.Marshal(s)
}

// ToPrettyJSON serializes the specification to indented JSON bytes.
func (s *Spec) ToPrettyJSON() ([]byte, error) {
	return json.MarshalIndent(s, "", "  ")
}

// Clone deep-copies the Spec via JSON roundtrip so concurrent readers never race with mutations.
func (s *Spec) Clone() *Spec {
	if s == nil {
		return nil
	}
	raw, err := json.Marshal(s)
	if err != nil {
		cp := *s
		return &cp
	}
	var out Spec
	if err := json.Unmarshal(raw, &out); err != nil {
		cp := *s
		return &cp
	}
	if out.Paths == nil {
		out.Paths = map[string]*PathItem{}
	}
	return &out
}

// Info describes API metadata.
type Info struct {
	Title          string   `json:"title"`
	Version        string   `json:"version"`
	Summary        string   `json:"summary,omitempty"`
	Description    string   `json:"description,omitempty"`
	TermsOfService string   `json:"termsOfService,omitempty"`
	Contact        *Contact `json:"contact,omitempty"`
	License        *License `json:"license,omitempty"`
}

// Contact describes API contact information.
type Contact struct {
	Name  string `json:"name,omitempty"`
	URL   string `json:"url,omitempty"`
	Email string `json:"email,omitempty"`
}

// License describes API license metadata (supports OpenAPI 3.1 SPDX identifier).
type License struct {
	Name       string `json:"name"`
	Identifier string `json:"identifier,omitempty"`
	URL        string `json:"url,omitempty"`
}

// MITLicense returns an SPDX MIT License value.
func MITLicense() License {
	return License{Name: "MIT", Identifier: "MIT"}
}

// Server describes a target API server URL.
type Server struct {
	URL         string `json:"url"`
	Description string `json:"description,omitempty"`
}

// NewServer constructs a Server pointing to url.
func NewServer(url string, description ...string) Server {
	s := Server{URL: url}
	if len(description) > 0 {
		s.Description = description[0]
	}
	return s
}

// Tag groups operations in API documentation UIs.
type Tag struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// NewTag constructs a Tag with an optional description.
func NewTag(name string, description ...string) Tag {
	t := Tag{Name: name}
	if len(description) > 0 {
		t.Description = description[0]
	}
	return t
}

// PathItem groups operations available on a single API path.
type PathItem struct {
	Summary     string      `json:"summary,omitempty"`
	Description string      `json:"description,omitempty"`
	Get         *Operation  `json:"get,omitempty"`
	Post        *Operation  `json:"post,omitempty"`
	Put         *Operation  `json:"put,omitempty"`
	Patch       *Operation  `json:"patch,omitempty"`
	Delete      *Operation  `json:"delete,omitempty"`
	Head        *Operation  `json:"head,omitempty"`
	Options     *Operation  `json:"options,omitempty"`
	Parameters  []Parameter `json:"parameters,omitempty"`
}

// NewPathItem constructs an empty PathItem.
func NewPathItem() *PathItem { return &PathItem{} }

func (p *PathItem) WithSummary(summary string) *PathItem     { p.Summary = summary; return p }
func (p *PathItem) WithDescription(desc string) *PathItem    { p.Description = desc; return p }
func (p *PathItem) AddParameter(param Parameter) *PathItem   { p.Parameters = append(p.Parameters, param); return p }
func (p *PathItem) WithGet(op *Operation) *PathItem          { p.Get = op; return p }
func (p *PathItem) WithPost(op *Operation) *PathItem         { p.Post = op; return p }
func (p *PathItem) WithPut(op *Operation) *PathItem          { p.Put = op; return p }
func (p *PathItem) WithPatch(op *Operation) *PathItem        { p.Patch = op; return p }
func (p *PathItem) WithDelete(op *Operation) *PathItem       { p.Delete = op; return p }
func (p *PathItem) WithHead(op *Operation) *PathItem         { p.Head = op; return p }
func (p *PathItem) WithOptions(op *Operation) *PathItem      { p.Options = op; return p }

// SetOperation assigns op to the matching HTTP method slot on PathItem.
func (p *PathItem) SetOperation(method HTTPMethod, op *Operation) *PathItem {
	switch method {
	case MethodGet:
		p.Get = op
	case MethodPost:
		p.Post = op
	case MethodPut:
		p.Put = op
	case MethodPatch:
		p.Patch = op
	case MethodDelete:
		p.Delete = op
	case MethodHead:
		p.Head = op
	case MethodOptions:
		p.Options = op
	}
	return p
}

// Merge overlays present operations and metadata from other onto p.
func (p *PathItem) Merge(other *PathItem) {
	if other == nil {
		return
	}
	if other.Summary != "" {
		p.Summary = other.Summary
	}
	if other.Description != "" {
		p.Description = other.Description
	}
	if other.Get != nil {
		p.Get = other.Get
	}
	if other.Post != nil {
		p.Post = other.Post
	}
	if other.Put != nil {
		p.Put = other.Put
	}
	if other.Patch != nil {
		p.Patch = other.Patch
	}
	if other.Delete != nil {
		p.Delete = other.Delete
	}
	if other.Head != nil {
		p.Head = other.Head
	}
	if other.Options != nil {
		p.Options = other.Options
	}
	if len(other.Parameters) > 0 {
		p.Parameters = append(p.Parameters, other.Parameters...)
	}
}

// Operation describes a single HTTP operation on a path.
type Operation struct {
	Summary     string                 `json:"summary,omitempty"`
	Description string                 `json:"description,omitempty"`
	OperationID string                 `json:"operationId,omitempty"`
	Tags        []string               `json:"tags,omitempty"`
	Parameters  []Parameter            `json:"parameters,omitempty"`
	RequestBody *RequestBody           `json:"requestBody,omitempty"`
	Responses   map[string]*Response   `json:"responses"`
	Security    *[]SecurityRequirement `json:"security,omitempty"`
	Deprecated  bool                   `json:"deprecated,omitempty"`
}

// NewOperation creates a new Operation.
func NewOperation() *Operation {
	return &Operation{Responses: map[string]*Response{}}
}

func (o *Operation) WithSummary(summary string) *Operation     { o.Summary = summary; return o }
func (o *Operation) WithDescription(desc string) *Operation    { o.Description = desc; return o }
func (o *Operation) WithOperationID(id string) *Operation      { o.OperationID = id; return o }
func (o *Operation) WithTag(tag string) *Operation             { o.Tags = append(o.Tags, tag); return o }
func (o *Operation) WithTags(tags ...string) *Operation        { o.Tags = append(o.Tags, tags...); return o }
func (o *Operation) AddParameter(param Parameter) *Operation   { o.Parameters = append(o.Parameters, param); return o }
func (o *Operation) WithRequestBody(rb *RequestBody) *Operation { o.RequestBody = rb; return o }
func (o *Operation) WithDeprecated(dep bool) *Operation        { o.Deprecated = dep; return o }

// WithJSONRequestBody attaches an application/json RequestBody with schema.
func (o *Operation) WithJSONRequestBody(schema *Schema, required bool) *Operation {
	o.RequestBody = JSONRequestBody(schema, required)
	return o
}

// AddResponse adds a Response under status key (e.g. "200", "4XX", "default").
func (o *Operation) AddResponse(status string, resp *Response) *Operation {
	if o.Responses == nil {
		o.Responses = map[string]*Response{}
	}
	o.Responses[status] = resp
	return o
}

// AddStatusResponse adds a Response under an integer HTTP status code (e.g. 204).
func (o *Operation) AddStatusResponse(statusCode int, resp *Response) *Operation {
	return o.AddResponse(strconv.Itoa(statusCode), resp)
}

// WithJSONResponse adds an application/json response for the given HTTP status code.
func (o *Operation) WithJSONResponse(statusCode int, description string, schema *Schema) *Operation {
	return o.AddStatusResponse(statusCode, JSONResponse(description, schema))
}

// WithSecurity appends a security requirement to this operation (overriding spec-level security).
func (o *Operation) WithSecurity(schemeName string, scopes ...string) *Operation {
	sc := slices.Clone(scopes)
	if sc == nil {
		sc = []string{}
	}
	if o.Security == nil {
		list := []SecurityRequirement{}
		o.Security = &list
	}
	*o.Security = append(*o.Security, SecurityRequirement{schemeName: sc})
	return o
}

// NoSecurity explicitly marks this operation as public ("security": []).
func (o *Operation) NoSecurity() *Operation {
	empty := []SecurityRequirement{}
	o.Security = &empty
	return o
}

// ParameterLocation specifies where an OpenAPI Parameter is passed.
type ParameterLocation string

const (
	InPath   ParameterLocation = "path"
	InQuery  ParameterLocation = "query"
	InHeader ParameterLocation = "header"
	InCookie ParameterLocation = "cookie"
)

// Parameter describes a path, query, header, or cookie parameter.
type Parameter struct {
	Name        string            `json:"name"`
	In          ParameterLocation `json:"in"`
	Description string            `json:"description,omitempty"`
	Required    bool              `json:"required"`
	Deprecated  bool              `json:"deprecated,omitempty"`
	Schema      *Schema           `json:"schema,omitempty"`
	Example     any               `json:"example,omitempty"`
}

// PathParam creates a required path parameter (in: "path", required: true).
func PathParam(name string, schema *Schema) Parameter {
	return Parameter{Name: name, In: InPath, Required: true, Schema: schema}
}

// QueryParam creates a query parameter (in: "query").
func QueryParam(name string, schema *Schema, required bool) Parameter {
	return Parameter{Name: name, In: InQuery, Required: required, Schema: schema}
}

// HeaderParam creates a header parameter (in: "header").
func HeaderParam(name string, schema *Schema, required bool) Parameter {
	return Parameter{Name: name, In: InHeader, Required: required, Schema: schema}
}

// CookieParam creates a cookie parameter (in: "cookie").
func CookieParam(name string, schema *Schema, required bool) Parameter {
	return Parameter{Name: name, In: InCookie, Required: required, Schema: schema}
}

func (p Parameter) WithDescription(desc string) Parameter { p.Description = desc; return p }
func (p Parameter) WithRequired(req bool) Parameter       { p.Required = req; return p }
func (p Parameter) WithDeprecated(dep bool) Parameter     { p.Deprecated = dep; return p }
func (p Parameter) WithExample(ex any) Parameter          { p.Example = ex; return p }

// MediaType describes a schema and example(s) for a specific MIME content type.
type MediaType struct {
	Schema   *Schema        `json:"schema,omitempty"`
	Example  any            `json:"example,omitempty"`
	Examples map[string]any `json:"examples,omitempty"`
}

// NewMediaType builds a MediaType wrapping schema.
func NewMediaType(schema *Schema) MediaType {
	return MediaType{Schema: schema}
}

func (m MediaType) WithExample(example any) MediaType {
	m.Example = example
	return m
}

// RequestBody describes an operation's request payload.
type RequestBody struct {
	Description string               `json:"description,omitempty"`
	Content     map[string]MediaType `json:"content"`
	Required    bool                 `json:"required,omitempty"`
}

// NewRequestBody creates an empty RequestBody.
func NewRequestBody() *RequestBody {
	return &RequestBody{Content: map[string]MediaType{}}
}

// JSONRequestBody creates an application/json RequestBody.
func JSONRequestBody(schema *Schema, required bool) *RequestBody {
	return &RequestBody{
		Content: map[string]MediaType{
			ApplicationJSON: NewMediaType(schema),
		},
		Required: required,
	}
}

func (rb *RequestBody) WithDescription(desc string) *RequestBody { rb.Description = desc; return rb }
func (rb *RequestBody) WithRequired(req bool) *RequestBody       { rb.Required = req; return rb }
func (rb *RequestBody) WithContent(mediaType string, mt MediaType) *RequestBody {
	if rb.Content == nil {
		rb.Content = map[string]MediaType{}
	}
	rb.Content[mediaType] = mt
	return rb
}

// Response describes an HTTP response returned by an Operation.
type Response struct {
	Description string               `json:"description"`
	Content     map[string]MediaType `json:"content,omitempty"`
	Headers     map[string]any       `json:"headers,omitempty"`
}

// NewResponse creates a Response with description and no body (e.g. 204 No Content).
func NewResponse(description string) *Response {
	return &Response{Description: description}
}

// JSONResponse creates an application/json Response with description and schema.
func JSONResponse(description string, schema *Schema) *Response {
	return NewResponse(description).WithContent(ApplicationJSON, NewMediaType(schema))
}

func (r *Response) WithContent(mediaType string, mt MediaType) *Response {
	if r.Content == nil {
		r.Content = map[string]MediaType{}
	}
	r.Content[mediaType] = mt
	return r
}

func (r *Response) WithHeader(name string, header any) *Response {
	if r.Headers == nil {
		r.Headers = map[string]any{}
	}
	r.Headers[name] = header
	return r
}

// Components holds reusable schemas and security schemes.
type Components struct {
	Schemas         map[string]*Schema        `json:"schemas,omitempty"`
	SecuritySchemes map[string]SecurityScheme `json:"securitySchemes,omitempty"`
}

// IsEmpty reports whether Components contains neither schemas nor security schemes.
func (c *Components) IsEmpty() bool {
	return c == nil || (len(c.Schemas) == 0 && len(c.SecuritySchemes) == 0)
}

// APIKeyLocation identifies where an apiKey SecurityScheme transmits its credential.
type APIKeyLocation string

const (
	APIKeyInHeader APIKeyLocation = "header"
	APIKeyInQuery  APIKeyLocation = "query"
	APIKeyInCookie APIKeyLocation = "cookie"
)

// OAuthFlow describes a single OAuth 2.0 flow inside OAuthFlows.
type OAuthFlow struct {
	AuthorizationURL string            `json:"authorizationUrl,omitempty"`
	TokenURL         string            `json:"tokenUrl,omitempty"`
	RefreshURL       string            `json:"refreshUrl,omitempty"`
	Scopes           map[string]string `json:"scopes"`
}

// OAuthFlows configures OAuth 2.0 flows for an oauth2 SecurityScheme.
type OAuthFlows struct {
	AuthorizationCode *OAuthFlow `json:"authorizationCode,omitempty"`
	ClientCredentials *OAuthFlow `json:"clientCredentials,omitempty"`
	Implicit          *OAuthFlow `json:"implicit,omitempty"`
	Password          *OAuthFlow `json:"password,omitempty"`
}

// SecurityScheme describes an OpenAPI 3.1 securityScheme object.
type SecurityScheme struct {
	Type             string         `json:"type"`
	Description      string         `json:"description,omitempty"`
	Name             string         `json:"name,omitempty"`
	In               APIKeyLocation `json:"in,omitempty"`
	Scheme           string         `json:"scheme,omitempty"`
	BearerFormat     string         `json:"bearerFormat,omitempty"`
	Flows            *OAuthFlows    `json:"flows,omitempty"`
	OpenIDConnectURL string         `json:"openIdConnectUrl,omitempty"`
}

// BearerSecurityScheme builds an HTTP Bearer security scheme.
func BearerSecurityScheme(bearerFormat ...string) SecurityScheme {
	var fmtStr string
	if len(bearerFormat) > 0 {
		fmtStr = bearerFormat[0]
	}
	return HTTPSecurityScheme("bearer", fmtStr)
}

// HTTPSecurityScheme builds a generic HTTP authentication scheme (e.g. "basic", "bearer").
func HTTPSecurityScheme(scheme, bearerFormat string) SecurityScheme {
	return SecurityScheme{
		Type:         "http",
		Scheme:       scheme,
		BearerFormat: bearerFormat,
	}
}

// APIKeyHeaderScheme builds an apiKey security scheme passed via HTTP header.
func APIKeyHeaderScheme(headerName string) SecurityScheme {
	return SecurityScheme{
		Type: "apiKey",
		Name: headerName,
		In:   APIKeyInHeader,
	}
}

// APIKeyQueryScheme builds an apiKey security scheme passed via query parameter.
func APIKeyQueryScheme(paramName string) SecurityScheme {
	return SecurityScheme{
		Type: "apiKey",
		Name: paramName,
		In:   APIKeyInQuery,
	}
}

// APIKeyCookieScheme builds an apiKey security scheme passed via cookie.
func APIKeyCookieScheme(cookieName string) SecurityScheme {
	return SecurityScheme{
		Type: "apiKey",
		Name: cookieName,
		In:   APIKeyInCookie,
	}
}

// OAuth2AuthorizationCodeScheme builds an OAuth 2.0 Authorization Code security scheme.
func OAuth2AuthorizationCodeScheme(authorizationURL, tokenURL string, scopes map[string]string) SecurityScheme {
	sc := map[string]string{}
	for k, v := range scopes {
		sc[k] = v
	}
	return SecurityScheme{
		Type: "oauth2",
		Flows: &OAuthFlows{
			AuthorizationCode: &OAuthFlow{
				AuthorizationURL: authorizationURL,
				TokenURL:         tokenURL,
				Scopes:           sc,
			},
		},
	}
}

// OpenIDConnectScheme builds an OpenID Connect Discovery security scheme.
func OpenIDConnectScheme(openIDConnectURL string) SecurityScheme {
	return SecurityScheme{
		Type:             "openIdConnect",
		OpenIDConnectURL: openIDConnectURL,
	}
}

// WithDescription attaches a description to the SecurityScheme.
func (s SecurityScheme) WithDescription(desc string) SecurityScheme {
	s.Description = desc
	return s
}
