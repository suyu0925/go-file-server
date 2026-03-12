# Stage 1: Build frontend
FROM node:20-alpine AS frontend-builder

WORKDIR /app/frontend

COPY frontend/package.json ./
RUN npm install

COPY frontend/ ./
RUN npm run build

# Stage 2: Build backend
FROM golang:1.25-alpine AS backend-builder

WORKDIR /app

RUN go env -w GOPROXY=https://goproxy.cn,direct

COPY backend/go.mod backend/go.sum* ./
RUN go mod download || true

COPY backend/main.go ./

# Copy frontend dist to backend for embedding
COPY --from=frontend-builder /app/frontend/dist ./dist

RUN CGO_ENABLED=0 GOOS=linux go build -o server main.go

# Stage 3: Runtime
FROM alpine:latest

WORKDIR /app

COPY --from=backend-builder /app/server .

RUN mkdir -p /app/data

EXPOSE 8207

ENV GIN_MODE=release
ENV PORT=8207
ENV SERVE_DIR=/app/data

CMD ["./server"]
