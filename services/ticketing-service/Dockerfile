# syntax=docker/dockerfile:1

# -----------------------------------------------------------------------------
# Stage 1: Compile shared proto/payment.proto & build static Go binary
# -----------------------------------------------------------------------------
FROM golang:1.24-alpine AS builder

RUN apk add --no-cache protobuf protobuf-dev \
    && go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.5 \
    && go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.5.1

ENV PATH="/go/bin:${PATH}"

WORKDIR /src/services/ticketing-service

COPY services/ticketing-service/go.mod services/ticketing-service/go.sum ./
RUN go mod download

COPY proto/payment.proto /src/proto/payment.proto
COPY services/ticketing-service ./

RUN mkdir -p internal/pb/paymentv1 \
    && protoc -I/src/proto \
        --go_out=internal/pb/paymentv1 --go_opt=paths=source_relative \
        --go-grpc_out=internal/pb/paymentv1 --go-grpc_opt=paths=source_relative \
        /src/proto/payment.proto \
    && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/ticketing-service ./cmd/server

# -----------------------------------------------------------------------------
# Stage 2: Minimal production runtime (internal port 8003)
# -----------------------------------------------------------------------------
FROM alpine:3.21 AS runtime

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S appgroup \
    && adduser -S -G appgroup appuser

COPY --from=builder /out/ticketing-service /usr/local/bin/ticketing-service

USER appuser

EXPOSE 8003

ENTRYPOINT ["/usr/local/bin/ticketing-service"]
