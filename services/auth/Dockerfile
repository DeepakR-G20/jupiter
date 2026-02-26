FROM golang:1.24-alpine AS builder
RUN apk add --no-cache git
WORKDIR /build
COPY go.work ./
COPY go.work.sum* ./
COPY services/ services/
COPY proto/ proto/
RUN cd services/auth && CGO_ENABLED=0 go build -ldflags="-s -w" -o /bin/auth ./cmd/auth

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /bin/auth /usr/local/bin/auth
USER nobody:nobody
EXPOSE 9002
ENTRYPOINT ["auth"]
