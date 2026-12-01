# syntax=docker/dockerfile:1
# Multi-arch build: the UI and the Go compile run on the build host and cross-compile for the target.

FROM --platform=$BUILDPLATFORM node:22-alpine AS ui
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
# vite writes to ../internal/ui/dist
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.26 AS build
ARG TARGETOS TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=ui /src/internal/ui/dist ./internal/ui/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags '-s -w' -o /out/dropbridge ./cmd/dropbridge
# empty, correctly owned directories for the nonroot user (distroless has no shell to mkdir)
RUN mkdir -p /out/data /out/shares && chown -R 65532:65532 /out/data /out/shares

FROM gcr.io/distroless/static-debian12:nonroot
LABEL org.opencontainers.image.source="https://github.com/doccaz/dropbridge" \
      org.opencontainers.image.title="dropbridge" \
      org.opencontainers.image.description="Temporary web file server for exchanging files through firewalls"
COPY --from=build /out/dropbridge /usr/local/bin/dropbridge
COPY --from=build --chown=65532:65532 /out/data /data
COPY --from=build --chown=65532:65532 /out/shares /shares
# Only folders beneath /shares can be shared; state (database, upload staging keys) lives in /data.
ENV DROPBRIDGE_DATA=/data \
    DROPBRIDGE_PARENT=/shares \
    DROPBRIDGE_PUBLIC_ADDR=:8080
EXPOSE 8080 8081
VOLUME ["/data"]
USER 65532:65532
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s CMD ["/usr/local/bin/dropbridge", "--healthcheck"]
ENTRYPOINT ["/usr/local/bin/dropbridge"]
