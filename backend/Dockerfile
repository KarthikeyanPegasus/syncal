FROM golang:1.23-alpine AS builder

WORKDIR /app

# Install git for dependencies if needed
RUN apk add --no-cache git

# Copy dependency files
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Build service entrypoint
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-w -s" -o /app/bin/api ./cmd/api

# Production Stage
FROM alpine:3.19

WORKDIR /app

# Install CA certificates for external HTTPS calls (calendar APIs)
RUN apk add --no-cache ca-certificates

# Copy compiled binary from builder stage
COPY --from=builder /app/bin/api /app/api

# Copy database migrations
COPY --from=builder /app/migrations /app/migrations

EXPOSE 8080

# Default command can be overridden in docker-compose.yml
CMD ["/app/api"]
