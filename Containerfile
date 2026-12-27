FROM golang:1.27.2 AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG TARGETARCH=amd64
ARG VERSION=0.1.0-dev
RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} go build -ldflags="-s -w -X github.com/RavaniRoshan/maintai/internal/control.Version=${VERSION}" -o /out/maintainer ./cmd/maintainer

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends git bubblewrap ca-certificates && rm -rf /var/lib/apt/lists/*
RUN useradd --create-home --uid 1000 maintainer
COPY --from=builder /out/maintainer /usr/local/bin/maintainer
USER maintainer
WORKDIR /home/maintainer
ENTRYPOINT ["/usr/local/bin/maintainer"]
CMD ["--help"]
