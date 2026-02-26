FROM golang:1.24-alpine AS builder
RUN apk add --no-cache git
WORKDIR /build
COPY go.work ./
COPY go.work.sum* ./
COPY services/ services/
COPY proto/ proto/
RUN cd services/marketdata && CGO_ENABLED=0 go build -ldflags="-s -w" -o /bin/marketdata ./cmd/marketdata

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /bin/marketdata /usr/local/bin/marketdata
USER nobody:nobody
EXPOSE 9003
ENTRYPOINT ["marketdata"]
