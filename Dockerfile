FROM golang:1.25-alpine AS builder

WORKDIR /app

# Configure proxy for faster builds if needed
RUN go env -w GOPROXY=https://goproxy.cn,direct

COPY go.mod go.sum ./
RUN go mod download

COPY main.go ./

RUN CGO_ENABLED=0 GOOS=linux go build -o server main.go

FROM alpine:latest

WORKDIR /app

COPY --from=builder /app/server .

# Create data directory
RUN mkdir -p /app/data

EXPOSE 8207

ENV GIN_MODE=release
ENV PORT=8207
ENV SERVE_DIR=/app/data

CMD ["./server"]
