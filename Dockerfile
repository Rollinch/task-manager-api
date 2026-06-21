FROM golang:1.22-alpine AS builder
WORKDIR /src
RUN apk add --no-cache git ca-certificates
COPY go.mod ./
COPY . .
RUN go mod download
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/app ./cmd/api

FROM gcr.io/distroless/static-debian12
WORKDIR /
COPY --from=builder /out/app /app
COPY config /config
COPY migrations /migrations
EXPOSE 8080
ENTRYPOINT ["/app"]
