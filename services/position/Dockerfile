FROM golang:1.24-alpine AS builder
RUN apk add --no-cache git
WORKDIR /build
COPY go.work ./
COPY go.work.sum* ./
COPY services/ services/
COPY proto/ proto/
RUN cd services/position && CGO_ENABLED=0 go build -ldflags="-s -w" -o /bin/position ./cmd/position

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /bin/position /usr/local/bin/position
USER nobody:nobody
EXPOSE 9004
ENTRYPOINT ["position"]
