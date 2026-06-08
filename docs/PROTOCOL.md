# Socket.IO / Engine.IO Protocol Reference

This document covers upstream Socket.IO protocol behavior and why this service uses EIO3 instead of EIO4.

## Upstream references

- Java openHAB Cloud connector source:
  - https://github.com/openhab/openhab-addons/tree/main/bundles/org.openhab.io.openhabcloud
  - https://github.com/openhab/openhab-addons/blob/main/bundles/org.openhab.io.openhabcloud/src/main/java/org/openhab/io/openhabcloud/internal/CloudClient.java
- openHAB Cloud server:
  - https://github.com/openhab/openhab-cloud

## Key Java behavior (why it appears stable)

The Java implementation uses `io.socket:socket.io-client:1.x` which speaks **EIO3**.
In EIO3, the **client** initiates pings and the server replies with pongs.

openHAB Cloud server (`socket-server.ts`) hooks `socket.conn.on('packet', ...)` and calls
`handlePing()` → Redis lock renewal **only when it receives a ping from the client**:

```ts
socket.conn.on('packet', (packet: { type: string }) => {
  if (packet.type === 'ping') {
    this.handlePing(openhabSocket); // renews Redis lock
  }
});
```

The server is configured with `allowEIO3: true`, so EIO3 clients are accepted.

## Why the Go service went offline at ~70 s (EIO4 era)

The original Go client used **EIO4** (server sends pings, clients pong).
In that mode the server never receives a `ping` packet from the client, so
`handlePing` never fires, the Redis lock (TTL ≈ 60 s) expires, and myopenhab.org
marks the instance offline — even though the WebSocket itself was still open.

## Fix applied in this repo

- Switched to **EIO3** (`EIO=3` in polling and WebSocket URLs).
- Server auto-connects the root namespace (sends `40` to client); client must NOT send `40`.
- Added `clientPingLoop` that sends a `2` (EIO PING) at the negotiated `pingInterval`.
- Server replies with `3` (EIO PONG); that ping receipt triggers `handlePing` → lock renewed.
