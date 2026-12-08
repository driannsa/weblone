# weeb-clone v2: Vue 3 + bun frontend, Go backend
# Stage 1: build the frontend SPA
FROM oven/bun:1 AS frontend
WORKDIR /build
COPY frontend/package.json frontend/bun.lock ./
RUN bun install --frozen-lockfile
COPY frontend/ ./
RUN bun run build

# Stage 2: build the Go backend
# (go.mod requires Go >= 1.26 — the modernc.org/sqlite dependency floor)
FROM golang:1.26 AS backend
WORKDIR /build
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
# Release metadata (§4.1): CI passes the tag version + commit;
# local builds stay "dev". Deployers that cannot pass build args
# (Railway) fall back to the repo-root VERSION file.
ARG VERSION=dev
ARG COMMIT=
ARG BUILD_DATE=
COPY VERSION ./VERSION
RUN if [ "$VERSION" = "dev" ] && [ -f ./VERSION ]; then \
      VERSION=$(tr -d '[:space:]' < ./VERSION); \
    fi; \
    CGO_ENABLED=0 go build -trimpath \
    -ldflags "-X main.version=${VERSION} -X main.commit=${COMMIT} -X main.buildDate=${BUILD_DATE}" \
    -o /weeb-go .

# Stage 3: minimal runtime
FROM gcr.io/distroless/static-debian12
COPY --from=backend /weeb-go /weeb-go
COPY --from=frontend /build/dist /frontend/dist
WORKDIR /
EXPOSE 8078
CMD ["/weeb-go"]
