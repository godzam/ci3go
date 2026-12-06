FROM golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

FROM alpine:3.22
RUN apk add --no-cache ca-certificates && adduser -D -u 10001 app
WORKDIR /app
COPY --from=build /out/server /usr/local/bin/server
COPY application/views ./application/views
COPY assets ./assets
RUN mkdir -p storage uploads && chown app:app storage uploads
USER app
ENV CI_ENV=production ADDR=0.0.0.0:8080 SESSION_PATH=/app/storage/sessions
EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=5s --start-period=10s CMD ["server", "health"]
CMD ["server"]
