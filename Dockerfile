# ---- web ----
FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# ---- go ----
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
ARG VERSION=docker
RUN CGO_ENABLED=0 go build -ldflags "-s -w -X main.version=${VERSION}" -o /out/dji-dock-mcp ./cmd/dji-dock-mcp \
 && CGO_ENABLED=0 go build -ldflags "-s -w" -o /out/dock-simulator ./cmd/dock-simulator

# ---- runtime ----
FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata && mkdir -p /data
ENV TZ=Asia/Shanghai DATA_DIR=/data HTTP_ADDR=:8080 MQTT_EMBEDDED=true MQTT_EMBEDDED_ADDR=:1883
COPY --from=build /out/ /usr/local/bin/
VOLUME /data
EXPOSE 8080 1883
ENTRYPOINT ["dji-dock-mcp"]
