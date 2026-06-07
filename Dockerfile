FROM golang:1.22-alpine AS builder

WORKDIR /build

# Download dependencies first so this layer is cached separately.
COPY go.mod go.sum ./
RUN go mod download

# Ensure CA bundle exists for scratch runtime copy.
RUN apk --no-cache add ca-certificates

COPY . .
ARG TARGETOS=linux
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -buildvcs=false -ldflags="-s -w" -o oha-service-go .

# ── Runtime image ──────────────────────────────────────────────────────────────
FROM scratch

WORKDIR /app
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /build/oha-service-go .
USER 65532:65532

CMD ["./oha-service-go"]
