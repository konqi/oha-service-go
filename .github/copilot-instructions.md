# Copilot Instructions For oha-service-go

## Project Context

This repository is a Go service that bridges Home Assistant to openHAB Cloud.
It emulates enough of openHAB's REST surface to let openHAB Cloud and Google Home discover and control Home Assistant entities.

## Architecture Rules

- Keep domain logic in `internal/domain` (pure mapping, no network I/O).
- Keep Home Assistant API access in `internal/infra/haclient`.
- Keep openHAB Cloud protocol handling in `internal/infra/ohconnector`.
- New cross-layer dependencies should flow inward toward `internal/domain/ports` interfaces.

## Coding Guidelines

- Target Go 1.22+
- Prefer small, composable functions and explicit error wrapping with context.
- Preserve current log style (`log/slog`) and avoid logging secrets.
- Keep public behavior backward-compatible unless asked otherwise.
- Use table-driven tests for mapper and config behavior.

## Behavior Requirements

- Keep `HA_LABEL` support as backward-compatible alias for `HA_ENTITY_LABEL`.
- Preserve mapping semantics in `internal/domain/mapper` unless a change request explicitly states otherwise.
- Preserve openHAB Cloud wire compatibility in Socket.IO event handling.

## Validation Checklist

Before proposing changes, run:

1. `go test ./...`
2. `go vet ./...`
3. `gofmt -w` only on files touched by your change
