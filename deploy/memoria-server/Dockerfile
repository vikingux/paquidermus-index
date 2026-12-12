# syntax=docker/dockerfile:1
# memoria-server: the Paquidermus server as one static binary on distroless, non-root.
#   docker build -f deploy/memoria-server/Dockerfile \
#     --build-arg VERSION=v0.5.1 --build-arg COMMIT=$(git rev-parse --short HEAD) \
#     --build-arg PQ_LICENSE_PUBKEY="$(cat /path/outside/repo/vendor.pub)" \
#     -t memoria-server:v0.5.1 .
#   docker run -d -p 127.0.0.1:8080:8080 -v pq-data:/data \
#     -v /etc/paquidermus/license.json:/run/license.json:ro -e PAQUIDERMUS_LICENSE_FILE=/run/license.json \
#     memoria-server:v0.5.1
# PQ_LICENSE_PUBKEY is the PUBLIC key (not a secret). Without it the build is a dev build
# and the license is not checked. The private key never enters the build context.
# Static build: keyword search + optional local rerank; vectors (sqlite-vec, CGO) and
# pdftotext are in the full image (./Dockerfile).
ARG GO_VERSION=1.27

FROM golang:${GO_VERSION}-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=v0.5.1-dev
ARG COMMIT=unknown
ARG PQ_LICENSE_PUBKEY=
RUN LDF="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
 && if [ -n "${PQ_LICENSE_PUBKEY}" ]; then LDF="$LDF -X paquidermus/internal/licencia.publicKeyB64=${PQ_LICENSE_PUBKEY}"; fi \
 && CGO_ENABLED=0 go build -trimpath -ldflags "$LDF" -o /out/paquidermus ./cmd/paquidermus \
 && /out/paquidermus version \
 && mkdir -p /out/data

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/paquidermus /usr/local/bin/paquidermus
COPY --from=build --chown=65532:65532 /out/data /data
USER 65532:65532
ENV PAQUIDERMUS_ROOT=/data
VOLUME ["/data"]
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD ["/usr/local/bin/paquidermus", "healthcheck", "--url", "http://127.0.0.1:8080/healthz"]
ENTRYPOINT ["/usr/local/bin/paquidermus", "serve"]
