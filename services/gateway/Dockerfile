FROM golang:1.24-alpine AS builder
RUN apk add --no-cache git
WORKDIR /build
COPY go.work ./
COPY go.work.sum* ./
COPY services/ services/
COPY proto/ proto/
RUN cd services/gateway && CGO_ENABLED=0 go build -ldflags="-s -w" -o /bin/gateway ./cmd/gateway

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /bin/gateway /usr/local/bin/gateway
USER nobody:nobody
EXPOSE 8080
ENTRYPOINT ["gateway"]
