# AGENTS

## Purpose

Agent guidance for contributors and coding assistants working in this repository.

## What This Service Does

`oha-service-go` translates Home Assistant entities into openHAB Items for openHAB Cloud and maps incoming item commands back into Home Assistant service calls.

## Guardrails

- Do not add heavy framework dependencies for simple tasks.
- Keep startup and runtime behavior environment-variable driven.
- Keep logs useful for operations, but never log full secrets or tokens.
- Do not change item naming and command mapping semantics without updating docs and tests.

## Minimum Change Quality

For behavior changes:

1. Add or update tests.
2. Update README and relevant docs under `docs/`.
3. Confirm `go test ./...` passes.
