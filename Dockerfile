FROM --platform=$BUILDPLATFORM golang:1.24-alpine AS builder

WORKDIR /src

COPY go.mod ./
COPY cmd/ ./cmd/
COPY internal/ ./internal/

ARG TARGETOS=linux
ARG TARGETARCH=amd64

RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/check-google-region ./cmd/check-google-region

FROM alpine:3.21

LABEL maintainer="wade <wade67168@gmail.com>"
LABEL description="Monitor Google/YouTube IP region and send alerts on changes"

RUN apk add --no-cache ca-certificates tzdata && mkdir -p /var/tmp

COPY --from=builder /out/check-google-region /usr/local/bin/check-google-region

# Default environment variables
ENV DAEMON_MODE=true \
    CHECK_INTERVAL=3600 \
    INTERVAL=3600

# Start in daemon mode by default
CMD ["check-google-region", "--daemon"]
