FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/gotreon ./cmd/gotreon

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata ffmpeg && adduser -D -u 10001 gotreon && mkdir -p /data && chown gotreon /data
USER gotreon
WORKDIR /home/gotreon
COPY --from=build /out/gotreon /usr/local/bin/gotreon
ENV APP_ENV=production APP_ADDR=:8080 DATABASE_PATH=/data/gotreon.db STORAGE_PATH=/data/uploads
VOLUME /data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s CMD wget -qO- http://127.0.0.1:8080/healthz >/dev/null || exit 1
ENTRYPOINT ["gotreon"]
CMD ["serve"]
