# Build from source by default. The release packager can supply prebuilt
# artifacts in a disposable build context without reaching a registry.
ARG ARTIFACTS=compile
FROM --platform=$BUILDPLATFORM golang:1.26.7-bookworm AS toolchain
FROM scratch AS certificates
COPY --from=toolchain /etc/ssl/certs/ca-certificates.crt /ca-certificates.crt

FROM toolchain AS compile
WORKDIR /src
COPY go.mod go.sum ./
ARG GOPROXY=https://proxy.golang.org,direct
RUN --mount=type=cache,target=/go/pkg/mod go mod download || go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY prototype ./prototype
COPY packaging ./packaging
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build mkdir -p /out/data/qingdun && chmod 0700 /out/data/qingdun && \
    cp /etc/ssl/certs/ca-certificates.crt /out/ && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build \
      -mod=readonly -trimpath -buildvcs=false -ldflags="-s -w" -o /out/waf ./cmd/waf

FROM scratch AS offline
ARG TARGETARCH
COPY artifacts/${TARGETARCH}/waf /out/waf
COPY artifacts/ca-certificates.crt /out/
COPY artifacts/data/ /out/data/
FROM ${ARTIFACTS} AS package

FROM scratch
COPY --from=package /out/waf /usr/local/bin/waf
COPY --from=package /out/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=package --chown=65532:65532 --chmod=0700 /out/data/ /data/
ENV XDG_CONFIG_HOME=/data PATH=/usr/local/bin
USER 65532:65532
VOLUME ["/data"]
EXPOSE 8443 9080 9090
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD ["/usr/local/bin/waf","status"]
ENTRYPOINT ["/usr/local/bin/waf"]
CMD ["serve","-docker","-bind","0.0.0.0","-https-port","8443"]
