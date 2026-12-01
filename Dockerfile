FROM golang:1.24-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal

RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /out/cloudflare-signoz-exporter ./cmd/exporter

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=builder /out/cloudflare-signoz-exporter /usr/local/bin/cloudflare-signoz-exporter

USER 65532:65532
ENTRYPOINT ["/usr/local/bin/cloudflare-signoz-exporter"]
