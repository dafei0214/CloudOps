# ---- web console ----
FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN mkdir -p ../server/web/dist && npx vite build

# ---- server + agents ----
FROM golang:1.26-alpine AS go
WORKDIR /src/server
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
COPY --from=web /src/server/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/cloudops-server ./cmd/cloudops-server
RUN for t in linux/amd64 linux/arm64 linux/386 windows/amd64 windows/386; do \
      os=${t%/*}; arch=${t#*/}; ext=""; [ $os = windows ] && ext=".exe"; \
      CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w" \
        -o /out/agents/cloudops-agent-$os-$arch$ext ./cmd/cloudops-agent; \
    done && \
    for arch in amd64 386; do \
      CGO_ENABLED=0 GOOS=windows GOARCH=$arch go build -trimpath -ldflags "-s -w -H windowsgui" \
        -o /out/agents/cloudops-client-windows-$arch.exe ./cmd/cloudops-client; \
    done

# ---- runtime ----
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata && adduser -D -H -u 1000 cloudops
ENV TZ=Asia/Shanghai CLOUDOPS_DATA_DIR=/data CLOUDOPS_LISTEN=:8080
COPY --from=go /out/cloudops-server /app/cloudops-server
COPY --from=go /out/agents /app/agents
VOLUME /data
EXPOSE 8080
USER cloudops
ENTRYPOINT ["/app/cloudops-server"]
