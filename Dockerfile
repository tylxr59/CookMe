# syntax=docker/dockerfile:1
# Builds on the host's architecture and cross-compiles, so multi-arch
# images build fast without emulation.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG TARGETOS TARGETARCH
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/cookme ./cmd/cookme \
 && mkdir -p /out/data/recipes /out/data/images

FROM gcr.io/distroless/static-debian12
COPY --from=build /out/cookme /usr/local/bin/cookme
COPY --from=build --chown=65532:65532 /out/data /data
ENV COOKME_DATA_DIR=/data COOKME_ADDR=:8080
VOLUME /data
EXPOSE 8080
# Starts as root only to adopt /data's owner (or PUID/PGID), then Grubmoire
# drops to that user before opening anything. See cmd/cookme/privileges_linux.go.
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s CMD ["cookme", "healthcheck"]
ENTRYPOINT ["cookme"]
