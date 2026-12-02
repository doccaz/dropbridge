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
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/dropbridge ./cmd/dropbridge
# empty, correctly owned directories for the nonroot user (distroless has no shell to mkdir)
# /data is world-writable so compose can run the container as the uid that owns the shared folder
# (SHARE_UID); the named volume inherits these permissions on first use.
RUN mkdir -p /out/fs/data /out/fs/shares && chown -R 65532:65532 /out/fs && chmod 0777 /out/fs/data

FROM gcr.io/distroless/static-debian12:nonroot
ARG VERSION=dev
LABEL org.opencontainers.image.source="https://github.com/doccaz/dropbridge" \
      org.opencontainers.image.url="https://github.com/doccaz/dropbridge" \
      org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.title="dropbridge" \
      org.opencontainers.image.description="Temporary web file server for exchanging files through firewalls"
COPY --from=build /out/dropbridge /usr/local/bin/dropbridge
# the licence, the credits and the third-party licences travel with the image
COPY LICENSE NOTICE THIRD_PARTY_LICENSES.txt /licenses/
# copying a parent keeps the mode of /data (copying a directory itself would reset it to 0755)
COPY --from=build --chown=65532:65532 /out/fs/ /
# Only folders beneath /shares can be shared; state (database, upload staging keys) lives in /data.
ENV DROPBRIDGE_DATA=/data \
    DROPBRIDGE_PARENT=/shares \
    DROPBRIDGE_PUBLIC_ADDR=:8080
EXPOSE 8080 8081
VOLUME ["/data"]
USER 65532:65532
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s CMD ["/usr/local/bin/dropbridge", "--healthcheck"]
ENTRYPOINT ["/usr/local/bin/dropbridge"]
