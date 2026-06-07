# oha-service-go

A Go compatibility layer that bridges **Home Assistant** entities to the **openHAB Cloud** (e.g. `myopenhab.org`).  
It emulates a local openHAB instance over Socket.IO v4, exposes entities tagged with a configurable label as openHAB Items — including Google Assistant metadata for voice control — and routes incoming openHAB commands back to Home Assistant service calls.

## Relationship to oha-service (Rust)

This project is the twin service of `oha-service` (Rust), with the same high-level goal: bridge Home Assistant to openHAB Cloud.

Rust repository: https://github.com/konqi/oha-service

The practical difference is in Socket.IO/Engine.IO keepalive behavior:

- The Rust implementation currently relies on a reconnect-based keepalive workaround.
- This Go implementation supports EIO3 client ping semantics directly, so it can keep the cloud connection alive without reconnect churn.

In practice that usually means smoother long-running behavior for the cloud connection in this Go version.

## myopenhab.org usage note

If you use this service with `myopenhab.org`, make sure your usage stays within the myopenHAB Terms of Service and fair-use expectations.

Also: thank you to the myopenhab.org team and contributors for running a great service for the community.

## How it works

```
Home Assistant  ←──REST──→  oha-service-go  ←──Socket.IO──→  openHAB Cloud  ←──→  Google Home
```

1. On every request from the cloud the service fetches entities labelled `cloud` (configurable) from Home Assistant.
2. It converts them to openHAB Items including `ga` metadata for Google Home device discovery.
3. Incoming commands are translated back to Home Assistant service calls (`turn_on`, `turn_off`, `light/turn_on`, etc.).

## Configuration

Create a `.env` file (copy from `.env.sample`) or set environment variables:

| Variable | Required | Default | Description |
|---|---|---|---|
| `HOME_ASSISTANT_URL` | Yes | — | HA base URL, e.g. `http://homeassistant.local:8123` |
| `HOME_ASSISTANT_TOKEN` | Yes | — | Long-lived access token (HA profile → bottom) |
| `OPENHAB_CLOUD_URL` | Yes | — | openHAB Cloud URL, e.g. `https://myopenhab.org` |
| `OPENHAB_UUID` | Yes | — | UUID registered on the openHAB Cloud portal |
| `OPENHAB_SECRET` | Yes | — | Secret registered on the openHAB Cloud portal |
| `HA_ENTITY_LABEL` | No | `cloud` | Label used to select HA entities to expose |
| `HA_DEVICE_LABEL` | No | — | Additional label to select entities via their parent device |
| `HA_EXPOSE_FILTER` | No | `*` | Domain/class filter (see below) |
| `LOG_LEVEL` | No | `info` | `trace`/`debug`/`info`/`warn`/`error` |
| `LOG_COLOR` | No | `auto` | `auto`/`always`/`never` (also respects `NO_COLOR`) |

`HA_LABEL` is accepted as a backward-compatible alias for `HA_ENTITY_LABEL`.

### `HA_EXPOSE_FILTER` syntax

| Value | Effect |
|---|---|
| `*` or empty | Expose all supported domains |
| `light,switch,cover` | Expose those domains only |
| `sensor(temperature,humidity),light` | Only temperature/humidity sensors plus all lights |
| `shutter` | Alias for `cover` |

## Entity mapping

| HA domain | openHAB type | GA value | State | Command |
|---|---|---|---|---|
| `switch`, `input_boolean` | `Switch` | `Switch` | `on→ON`, `off→OFF` | `ON/OFF → turn_on/turn_off` |
| `binary_sensor` | `Contact` | `Sensor` | `on→OPEN`, `off→CLOSED` | read-only |
| `sensor` (numeric) | `Number` | `TemperatureSensor` / `HumiditySensor` / `Sensor` | float string | read-only |
| `light` (on/off only) | `Switch` | `Light` | `on→ON`, `off→OFF` | `ON/OFF` |
| `light` (brightness) | `Dimmer` | `Light` | brightness % | `ON/OFF/0-100` |
| `light` (color) | `Color` | `Light` | `hue,sat,brightness` | `ON/OFF/pct/h,s,b` |
| `cover` | `Rollershutter` | `Blinds` | `100-ha_position` | `UP/DOWN/STOP/0-100` |

## Running with Dev Container (recommended)

Open this folder in VS Code and choose **Reopen in Container**. The container uses the official `mcr.microsoft.com/devcontainers/go:1.22-bookworm` image; `go mod tidy` runs automatically on container creation.

```bash
# Inside the container:
go run .

# Or build a binary:
go build -o oha-service-go .
```

## Running with Docker

```bash
docker build -t oha-service-go .
docker run --env-file .env oha-service-go
```

## Running standalone

Requires Go 1.22+.

```bash
cp .env.sample .env
# edit .env with your values
go mod tidy
go run .
```

## Development and repository automation

This repository includes standard GitHub automation and contributor guidance:

- CI workflow: `.github/workflows/ci.yml` (format check, `go vet`, tests, build)
- Docker workflow: `.github/workflows/docker.yml` (build on PRs, publish to GHCR on `main` and tags)
- Dependency updates: `.github/dependabot.yml`
- Copilot guidance: `.github/copilot-instructions.md`
- Agent guidance: `AGENTS.md`
- Contribution guide: `CONTRIBUTING.md`
- Architecture notes: `docs/ARCHITECTURE.md`
- Operations runbook: `docs/OPERATIONS.md`

## Project layout

```
.
├── main.go                            # Composition root & signal handling
├── .github/
│   ├── workflows/
│   │   ├── ci.yml                     # CI checks: formatting, vet, test, build
│   │   └── docker.yml                 # Docker build and GHCR publish workflow
│   ├── dependabot.yml                 # Automated dependency update PRs
│   └── copilot-instructions.md        # Repo-specific Copilot coding guidance
├── AGENTS.md                          # Guidance for coding agents and assistants
├── CONTRIBUTING.md                    # Development and pull request expectations
├── docs/
│   ├── ARCHITECTURE.md                # Design and request lifecycle
│   └── OPERATIONS.md                  # Runtime troubleshooting and rollout notes
├── internal/
│   ├── config/                        # Environment loading & ExposeFilter parsing
│   ├── domain/
│   │   ├── models/                    # HomeAssistantEntity, OpenHABItem
│   │   ├── ports/                     # HAClient interface (dependency inversion)
│   │   └── mapper/                    # HA ↔ openHAB conversion logic (pure, no I/O)
│   └── infra/
│       ├── haclient/                  # HAClient implementation (net/http)
│       └── ohconnector/
│           ├── connector.go           # openHAB Cloud adapter (request routing)
│           └── socketio/              # Minimal Socket.IO v4 / Engine.IO v4 client
├── .devcontainer/devcontainer.json
└── Dockerfile
```
