# syntax=docker/dockerfile:1

# Build on the host's platform and cross-compile, so multi-arch images need
# no emulation. Keep the Go version in step with mise.toml and go.mod.
FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG TARGETOS TARGETARCH
# The version shown in the footer, such as v1.2.3; the workflow sets it.
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X main.version=$VERSION" -o /out/simstim ./cmd/simstim \
 && mkdir /out/themes

# Distroless: CA certificates, no shell, and a non-root user (65532).
FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/simstim /simstim
# An empty directory to mount your own themes on.
COPY --from=build /out/themes /themes
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s CMD ["/simstim", "-listen", ":8080", "-healthcheck"]
ENTRYPOINT ["/simstim"]
CMD ["-listen", ":8080", "-themes", "/themes"]
