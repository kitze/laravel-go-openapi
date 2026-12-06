# laravel-go-openapi

[![Go Reference](https://pkg.go.dev/badge/github.com/kitze/laravel-go-openapi.svg)](https://pkg.go.dev/github.com/kitze/laravel-go-openapi)
[![Go](https://img.shields.io/badge/Go-1.27+-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

Fluent OpenAPI 3.1.0 spec builder and zero-build interactive Scalar API docs handler (/api/docs) with CSP nonces for Laravel for Go.

Built for [Laravel for Go (`go.laravel.com`)](https://go.laravel.com).

## Installation

```bash
go get github.com/kitze/laravel-go-openapi
```

## Key Features

- Fluent, strongly-typed OpenAPI 3.1.0 specification builder (`NewSpec`, `NewPathItem`, `NewOperation`, `Schema`).
- Zero-build interactive Scalar UI mounted at `/api/docs` with Light/Dark/System themes.
- CSP nonce support and persisted `x-api-key` / `Bearer` authentication in the docs playground.
- Serves canonical `/api/openapi.json` alongside interactive documentation.

## Quick Start

Register the package in your Laravel for Go `bootstrap/app.go`:

```go
package bootstrap

import (
	"github.com/kitze/laravel-go-openapi"
	laravel "go.laravel.com"
)

func Options() laravel.Options {
	return laravel.Options{
		Packages: []laravel.Package{
			openapi.New(),
		},
	}
}

// Retrieve and attach your spec:
// openapi.From(r).SetSpec(openapi.NewSpec("My API", "1.0.0"))
```

## Verification

```bash
go vet ./...
go test -race -count=1 ./...
```

## License

MIT — see [LICENSE](LICENSE).
