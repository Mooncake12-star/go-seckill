# Build stage
FROM golang:1.27-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/consumer ./cmd/consumer \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/benchinit ./cmd/benchinit

# Runtime stage
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=builder /out/api /out/consumer /out/benchinit ./
COPY configs/config.yaml ./configs/config.yaml
EXPOSE 8080
CMD ["./api"]
