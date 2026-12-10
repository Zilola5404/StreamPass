# syntax=docker/dockerfile:1
FROM golang:1.26.12-bookworm AS build
WORKDIR /src

COPY go.mod go.sum* ./
COPY shared/ shared/
COPY backend/ backend/
COPY vendor-src/ vendor-src/

RUN CGO_ENABLED=0 GOOS=linux go build -o /out/healthmonitor ./backend/cmd/healthmonitor

FROM golang:1.26.12-bookworm AS relay-probe
WORKDIR /workspace/client/go_core
COPY client/go_core/ ./
COPY vendor-src/mobile/ /workspace/vendor-src/mobile/
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/relay-probe ./cmd/relay-probe

FROM gcr.io/distroless/static-debian12:nonroot AS run
COPY --from=build /out/healthmonitor /healthmonitor
COPY --from=relay-probe /out/relay-probe /relay-probe

USER nonroot:nonroot
ENTRYPOINT ["/healthmonitor"]
