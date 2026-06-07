# Architecture

## Overview

`oha-service-go` is a compatibility adapter between Home Assistant and openHAB Cloud.

Flow:

1. openHAB Cloud sends proxied REST requests over Socket.IO.
2. The connector routes requests to handlers (`/rest/items`, `/rest/sitemaps`, `/rest`).
3. Handlers fetch and filter Home Assistant states via the HA client.
4. Mapper logic converts HA entities to openHAB item representations.
5. Commands are translated back to HA service calls.

## Layering

- `internal/config`: environment loading and expose-filter parsing.
- `internal/domain/models`: cross-layer data structures.
- `internal/domain/ports`: dependency inversion interfaces.
- `internal/domain/mapper`: deterministic mapping and command translation.
- `internal/infra/haclient`: Home Assistant REST integration.
- `internal/infra/ohconnector`: Socket.IO/openHAB Cloud integration.

## Request Lifecycle

1. Receive `request` event from openHAB Cloud.
2. Decode method/path/body.
3. Execute route handler.
4. Emit `responseHeader`.
5. Emit `responseContentBinary`.
6. Emit `responseFinished`.

This ordering is required by openHAB Cloud's proxy protocol.
