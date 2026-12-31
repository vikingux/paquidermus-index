FROM golang:1.27-trixie
RUN apt-get update \
 && apt-get install -y --no-install-recommends age poppler-utils git ca-certificates \
 && rm -rf /var/lib/apt/lists/*
