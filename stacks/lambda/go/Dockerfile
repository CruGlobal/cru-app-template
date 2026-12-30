# GO_VERSION set by build.sh from .tool-versions
ARG GO_VERSION=1.27.5
# The builder runs on the build machine's own platform and cross-compiles for
# the image's platform (build.sh asks for linux/amd64), so it is fast on an
# arm64 Mac too.
FROM --platform=$BUILDPLATFORM public.ecr.aws/docker/library/golang:${GO_VERSION}-trixie AS build

WORKDIR /src

# Static binaries. The final image has no C library, no shell and nothing else
# to link against, so every binary in it must stand alone.
ENV CGO_ENABLED=0
ARG TARGETOS
ARG TARGETARCH

# Download modules first so this layer caches between code changes.
COPY go.mod go.sum ./
RUN go mod download

# The secrets-lambda-extension, built from source at the version go.mod pins
# (it is a `tool` there, so Dependabot's Go updates move it). Built here, it
# links against this app's Go and AWS SDK, not the ones its release was built
# with. It needs only go.mod, so it caches with the modules.
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/secrets github.com/CruGlobal/secrets-lambda-extension

COPY . .
# The function, named bootstrap as Lambda's own base images name it. The
# lambda.norpc tag leaves out the RPC mode only the retired go1.x runtime used.
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -tags lambda.norpc -trimpath -ldflags="-s -w" -o /out/bootstrap ./cmd/handler

# Datadog's Lambda extension, the static build. Keep the -alpine suffix: the
# plain tag is linked to glibc, which the base below does not have, and an
# extension that cannot start fails the function's init. Pinned by version and
# digest; Dependabot's docker updates bump both.
FROM public.ecr.aws/datadog/lambda-extension:107-alpine@sha256:7e99fbe9e32beb5a858633a4e0b245e33a730f5ec3009ce699a46974064d5e54 AS datadog

# distroless/static holds certificates, time zones and /etc/passwd, and that is
# all: no shell, no package manager, no C library. So nothing in this stage can
# be a script, and it can have no RUN line. Pinned by digest, which Dependabot
# bumps: under build-once, a new base only reaches the image with a commit.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

# NOTE: pipeline v2 is build-once. ONE env-agnostic image is promoted from
# release-candidate to production, so nothing environment-specific may be baked
# in. The aws/lambda/app Terraform module supplies PROJECT_NAME, ENVIRONMENT
# and the DD_* settings as function environment variables at deploy time.

# Lambda mounts its own copies over these two files, and can only do that if the
# image has them. distroless has neither. Without the localhost line, "localhost"
# is looked up in DNS: Datadog's Go library reaches its extension there before
# the function starts, and in a VPC the name can mean some other machine, so the
# function waits on it and never finishes starting. Docker adds both files to any
# container it runs, so a local run can't show that they are missing.
COPY <<EOF /etc/hosts
127.0.0.1 localhost
::1 localhost
EOF
COPY <<EOF /etc/resolv.conf
EOF

# Only the secrets binary. The extension's secrets-wrapper is a bash script,
# and there is no shell here to run it; `secrets exec` below does the same job.
COPY --from=build /out/secrets /opt/secrets-lambda-extension/bin/secrets

# Datadog metrics, traces and logs. The Datadog wrapper in cmd/handler/main.go
# sends this extension metrics and traces, and it forwards the logs. Lambda
# starts everything in /opt/extensions before the function. Only that folder is
# copied: the image's /opt/datadog_wrapper is a bash script for Java and .NET.
COPY --from=datadog /opt/extensions/ /opt/extensions/

# The function, where Lambda's own base images keep it.
ENV LAMBDA_TASK_ROOT=/var/task
WORKDIR /var/task
COPY --from=build /out/bootstrap /var/task/bootstrap

# How the function starts, with no shell anywhere in it:
#
#   secrets exec         puts the app's SSM parameters into the environment,
#                        then becomes the next program
#   /var/task/bootstrap  the function, which talks to Lambda itself
#
# If secrets can't read the parameters, it exits and the function fails to
# start. Keep this line: without it the function starts with no secrets.
ENTRYPOINT ["/opt/secrets-lambda-extension/bin/secrets", "exec", "--", "/var/task/bootstrap"]
# Terraform sets the function's own command, which replaces only this line. It
# reaches bootstrap as an argument, and bootstrap ignores it.
CMD ["bootstrap"]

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
