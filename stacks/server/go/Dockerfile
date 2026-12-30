# The app's container image: one static binary on a distroless base.
#
# Pipeline v2 builds it through ./build.sh, and `bin/task image` builds the same
# image on a laptop.
#
# GO_VERSION set by build.sh from .tool-versions, the one Go version source.
# internal/opstest fails when the default here differs, so the image is
# always built with the Go the tests ran on.
ARG GO_VERSION=1.27.5

# ---- build ------------------------------------------------------------------
# The generated code (templ views, sqlc queries) is committed and bin/task check
# fails when it is stale, so no generator runs here. Pages, static files,
# migrations and the OpenAPI document are embedded: the binary is the whole
# app.
#
# --platform=$BUILDPLATFORM with GOOS and GOARCH cross-compiles (an arm64
# laptop building the amd64 image) instead of compiling under emulation.
FROM --platform=$BUILDPLATFORM public.ecr.aws/docker/library/golang:${GO_VERSION}-trixie AS build
WORKDIR /src
# A static binary, so the final image needs no C library. GOTOOLCHAIN=local:
# build with this image's Go or fail. Never download one.
ENV CGO_ENABLED=0 GOTOOLCHAIN=local GOFLAGS=-mod=readonly
# Modules first, so a change to the code alone reuses this layer.
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
ARG TARGETOS
ARG TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

# ---- runtime ----------------------------------------------------------------
# distroless static: CA certificates, time zones and /etc/passwd. No shell
# and no package manager. The nonroot tag runs as uid 65532.
FROM gcr.io/distroless/static-debian13:nonroot

# DataDog logs source (one JSON object per line).
LABEL com.datadoghq.ad.logs='[{"source": "go"}]'

COPY --from=build /out/server /server

# NOTE: pipeline v2 is build-once: ONE env-agnostic image is promoted from
# release-candidate to production, so nothing environment-specific may be baked
# in. Read configuration from environment variables at runtime; Terraform and
# the secrets injection supply them per environment. APP_ENV is not one of
# those: the running container is always production, in every place it runs.
ENV APP_ENV=production

# The app listens on $PORT (default 8080); the platform routes traffic there.
# Cloud Run and ECS set PORT=8080 themselves. Setting it here too makes a
# plain `docker run` match them.
ENV PORT=8080
EXPOSE 8080
# CMD rather than ENTRYPOINT, so a Terraform `command` (a migrations job, a
# worker service, a scheduled task) replaces it on ECS as well as on Cloud
# Run: ECS's `command` only ever replaces CMD. With no argument the binary
# runs the web server.
CMD ["/server"]

# The commit this image is built from, passed by build-candidate as
# --build-arg GIT_SHA. Error reports send it as their code_version, so each
# error lines up with the release that shipped it. Empty for local builds, and
# placed near the end for the same reason as VERSION below.
ARG GIT_SHA=""
ENV GIT_SHA=${GIT_SHA}

# Build identity -> Datadog version (D10 bare suffix, e.g. 2026-07-24-10058).
# Passed by build-candidate as --build-arg VERSION (build.sh forwards
# $DOCKER_ARGS); "dev" for local builds. Runtime-only and last on purpose: a
# new build number then invalidates no earlier layer.
ARG VERSION="dev"
ENV DD_VERSION=${VERSION}
