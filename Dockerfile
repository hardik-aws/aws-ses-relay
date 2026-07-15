# syntax=docker/dockerfile:1

# ---- build stage ----
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build

WORKDIR /src

# Cache dependencies before copying the full source.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# Static, stripped binary:
#   CGO_ENABLED=0  -> no libc dependency, runs on distroless static / scratch
#   -trimpath      -> reproducible paths
#   -ldflags -s -w -> drop symbol table and DWARF to shrink the binary
#
# TARGETOS/TARGETARCH are provided by buildx so a single build stage can
# cross-compile for each requested platform (e.g. linux/amd64, linux/arm64).
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/aws-ses-relay .

# ---- runtime stage ----
# distroless/static:nonroot ships only CA certificates, /etc/passwd, tzdata and
# a non-root user (uid 65532). No shell, no package manager -> minimal attack
# surface. Suitable for a fully static CGO_ENABLED=0 binary.
FROM gcr.io/distroless/static:nonroot

COPY --from=build /out/aws-ses-relay /usr/local/bin/aws-ses-relay

# uid:gid 65532:65532 (the "nonroot" user baked into the base image).
USER nonroot:nonroot

EXPOSE 1025 9090
ENTRYPOINT ["aws-ses-relay"]
