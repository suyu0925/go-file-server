# Stage 1: Build Frontend
FROM node:20-alpine AS web-builder

WORKDIR /app/web

# Copy package files
COPY web/package.json web/package-lock.json* ./
RUN npm install

# Copy web source and build
COPY web/ ./
RUN npm run build

# Stage 2: Build Backend
FROM golang:1.25-alpine AS go-builder

WORKDIR /app

# Configure proxy for faster builds if needed
RUN go env -w GOPROXY=https://goproxy.cn,direct

COPY go.mod go.sum ./
RUN go mod download

COPY main.go ./

RUN CGO_ENABLED=0 GOOS=linux go build -o server main.go

# Stage 3: Production
FROM alpine:latest

WORKDIR /app

# Install ca-certificates for HTTPS
RUN apk --no-cache add ca-certificates

# Copy built artifacts
COPY --from=go-builder /app/server .
COPY --from=web-builder /app/web/dist ./web/dist

# Create data directory
RUN mkdir -p /app/data

EXPOSE 8207

ENV GIN_MODE=release
ENV PORT=8207
ENV SERVE_DIR=/app/data
ENV STATIC_DIR=/app/web/dist

CMD ["./server"]
