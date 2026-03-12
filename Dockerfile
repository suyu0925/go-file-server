FROM node:20-alpine AS frontend-builder

WORKDIR /app/web

COPY web/package.json web/package-lock.json ./
RUN npm install

COPY web/ ./
RUN npm run build

FROM golang:1.25-alpine AS backend-builder

WORKDIR /app

RUN go env -w GOPROXY=https://goproxy.cn,direct

COPY go.mod go.sum ./
RUN go mod download

COPY main.go ./
COPY --from=frontend-builder /app/web/dist ./web/dist

RUN CGO_ENABLED=0 GOOS=linux go build -o server main.go

FROM alpine:latest

WORKDIR /app

COPY --from=backend-builder /app/server .

RUN mkdir -p /app/data

EXPOSE 8207

ENV GIN_MODE=release
ENV PORT=8207
ENV SERVE_DIR=/app/data

CMD ["./server"]
