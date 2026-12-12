# syntax=docker/dockerfile:1
# Paquidermus server image: paquidermus (static) + paquidermus-vec (CGO, sqlite-vec) + pdftotext.
#   docker build --build-arg VERSION=v0.5.1 --build-arg COMMIT=$(git rev-parse --short HEAD) -t paquidermus:v0.5.1 .
#   docker run -d -p 127.0.0.1:8080:8080 -v pq-data:/data paquidermus:v0.5.1
ARG GO_VERSION=1.27

FROM golang:${GO_VERSION}-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=v0.5.1-dev
ARG COMMIT=unknown
RUN VERSION="$VERSION" COMMIT="$COMMIT" bash tools/build.sh \
 && ./dist/paquidermus version && ./dist/paquidermus-vec version

FROM debian:trixie-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates poppler-utils \
 && rm -rf /var/lib/apt/lists/* \
 && groupadd -g 10001 pq && useradd -u 10001 -g pq -M -d /data -s /usr/sbin/nologin pq \
 && mkdir -p /data && chown pq:pq /data
COPY --from=build /src/dist/paquidermus /src/dist/paquidermus-vec /usr/local/bin/
USER 10001:10001
ENV PAQUIDERMUS_ROOT=/data
VOLUME ["/data"]
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD ["paquidermus", "healthcheck", "--url", "http://127.0.0.1:8080/healthz"]
ENTRYPOINT ["paquidermus", "serve"]
