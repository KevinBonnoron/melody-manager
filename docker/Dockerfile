# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM oven/bun:1.4.5 AS client
WORKDIR /app
COPY package.json bun.lock ./
COPY patches ./patches
COPY apps/client/package.json apps/client/
COPY apps/website/package.json apps/website/
RUN bun install --frozen-lockfile
COPY apps/client/tsconfig.json apps/client/tsconfig.app.json apps/client/tsconfig.node.json apps/client/vite.config.ts apps/client/index.html apps/client/components.json apps/client/
COPY apps/client/src ./apps/client/src
COPY apps/client/public ./apps/client/public
RUN bun run build

FROM --platform=$BUILDPLATFORM golang:1.27-bookworm AS api
ARG TARGETARCH
# Which build this is, so that a running server can be asked rather than
# guessed at. Only the repository knows, and it is not in here: the image is
# built from apps/server/ alone, so nothing left unset can be worked out later.
ARG VERSION=
ARG BUILT_AT=
WORKDIR /src
COPY apps/server/go.mod apps/server/go.sum ./
RUN go mod download
COPY apps/server/ ./
# The client is compiled into the binary, and go:embed only reaches under the
# module, so it is copied in rather than mounted beside it at the end.
COPY --from=client /app/apps/client/dist ./client/dist
RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} \
    go build -trimpath \
      -ldflags="-s -w \
        -X github.com/KevinBonnoron/melody-manager/api/internal/version.Revision=${VERSION} \
        -X github.com/KevinBonnoron/melody-manager/api/internal/version.BuiltAt=${BUILT_AT}" \
      -o /melody-api .

FROM --platform=$BUILDPLATFORM alpine:latest AS ytdlp
ARG TARGETARCH
# Pinned, not "latest": the layer cache would freeze whichever release was
# current at first build, and a stale yt-dlp breaks YouTube playback. Keep in
# step with flake.nix.
ARG YTDLP_VERSION=2026.08.19
RUN apk add --no-cache curl \
    && ARCH=$(case "$TARGETARCH" in arm64) echo linux_aarch64 ;; amd64) echo linux ;; *) echo "unsupported $TARGETARCH" >&2 && exit 1 ;; esac) \
    && curl -fsSL "https://github.com/yt-dlp/yt-dlp/releases/download/${YTDLP_VERSION}/yt-dlp_${ARCH}" -o /yt-dlp \
    && chmod +x /yt-dlp

# Target arch, unlike the build stages: this bun ships in the image.
FROM oven/bun:1.4.5 AS bunruntime

FROM debian:bookworm-slim AS final
RUN apt-get update \
    && apt-get install -y --no-install-recommends ffmpeg ca-certificates curl \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /app
COPY --from=api /melody-api /app/melody-api
COPY --from=ytdlp /yt-dlp /usr/local/bin/yt-dlp
# yt-dlp needs a JavaScript runtime to solve YouTube's signature challenges.
COPY --from=bunruntime /usr/local/bin/bun /usr/local/bin/bun

ENV CONFIG_FILE=/config/config.json
EXPOSE 8090
VOLUME ["/app/pb_data", "/app/cache", "/config"]

HEALTHCHECK --interval=30s --timeout=10s --start-period=40s --retries=3 \
    CMD curl -fsS http://localhost:8090/api/health || exit 1

ENTRYPOINT ["/app/melody-api", "serve", "--http=0.0.0.0:8090"]
