FROM golang:1.22-alpine AS builder
WORKDIR /src
ENV GOPROXY=https://goproxy.cn,direct
ENV CGO_ENABLED=0
RUN apk add --no-cache ca-certificates
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -trimpath -ldflags="-s -w -buildid=" -o /out/mihomo-monitor .

FROM scratch
WORKDIR /app
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=builder /out/mihomo-monitor /app/mihomo-monitor
EXPOSE 18080
ENTRYPOINT ["/app/mihomo-monitor"]
CMD ["-config", "/app/config.json"]
