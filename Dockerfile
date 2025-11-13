FROM golang:1.24 AS builder

ENV CGO_ENABLED=1 GOOS=linux GOARCH=amd64

RUN apt-get update && apt-get install -y --no-install-recommends gcc g++ musl-dev && rm -rf /var/lib/apt/lists/*

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -o bot .

FROM debian:bookworm-slim

RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates && update-ca-certificates && rm -rf /var/lib/apt/lists/*

WORKDIR /app
COPY --from=builder /app .

CMD ["./bot"]
