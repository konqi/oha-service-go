# Operations

## Runtime Requirements

- Home Assistant reachable from the service runtime.
- openHAB Cloud credentials (`OPENHAB_UUID`, `OPENHAB_SECRET`).
- Valid Home Assistant long-lived token.

## Health and Logs

The service is long-running and writes structured logs via `log/slog`.

Important startup checks:

- Configuration loaded successfully.
- Socket.IO connection established.
- Labeled entities discovered.

## Common Failure Modes

1. `Configuration loading failed`
Cause: Missing required environment variable.
Action: Verify `.env` or deployment secret values.

2. `connect to openHAB Cloud`
Cause: Invalid cloud URL, UUID, secret, or network issue.
Action: Recheck credentials and connectivity.

3. `HA states API` or `HA template API` errors
Cause: HA URL/token issue or HA unavailable.
Action: Verify token, base URL, and HA health.

4. Items missing from cloud view
Cause: Label mismatch or `HA_EXPOSE_FILTER` excludes domain/class.
Action: Confirm `HA_ENTITY_LABEL`/`HA_DEVICE_LABEL` and filter syntax.

## Safe Rollout Checklist

1. Validate with `go test ./...` and `go build ./...`.
2. Deploy with conservative logging (`LOG_LEVEL=info`).
3. Confirm initial discovery in openHAB Cloud.
4. Test one command path per supported entity type.
