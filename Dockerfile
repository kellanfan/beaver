# Multi-stage build -> small final image (<30MB).
FROM golang:1.22-alpine AS builder
WORKDIR /src
COPY . .
# Dependencies are vendored so the image builds fully offline.
RUN CGO_ENABLED=0 GOOS=linux go build -mod=vendor -trimpath -ldflags="-s -w" -o /out/beaverd ./cmd/beaver

FROM scratch
COPY --from=builder /out/beaverd /beaverd
# CA certs for the OPA HTTPS call (if used); harmless if unused.
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
EXPOSE 8080
ENTRYPOINT ["/beaverd"]
