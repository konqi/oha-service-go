# Contributing

Thanks for contributing to `oha-service-go`.

## Local Setup

1. Install Go 1.22+.
2. Copy `.env.sample` to `.env` and provide valid values.
3. Install dependencies and run:

```bash
go mod tidy
go run .
```

## Development Commands

```bash
go test ./...
go vet ./...
go build ./...
```

## Pull Request Expectations

1. Keep changes scoped and focused.
2. Add tests for behavior changes.
3. Update docs when environment variables, mapping behavior, or workflows change.
4. Ensure CI is green.

## Commit Style

Conventional commits are preferred but not required.

Examples:

- `feat(mapper): support new sensor device class`
- `fix(connector): handle empty request id`
- `docs(readme): clarify HA_EXPOSE_FILTER examples`
