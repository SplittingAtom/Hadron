# syntax=docker/dockerfile:1

FROM node:22-alpine AS frontend

WORKDIR /app/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ .
RUN npm run build

FROM golang:1.27-alpine AS builder

# Set by CI to the release version and the commit being built. A local
# `docker build` leaves the defaults, which mark a development build.
ARG VERSION=dev
ARG COMMIT=unknown

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=frontend /app/web/dist /app/web/dist
RUN CGO_ENABLED=0 go build -tags embedspa -trimpath \
    -ldflags "-s -w \
      -X github.com/splittingatom/hadron/internal/version.Version=${VERSION} \
      -X github.com/splittingatom/hadron/internal/version.Commit=${COMMIT}" \
    -o /hadron ./cmd/hadron

# Distroless static: CA certificates, no shell, no package manager, and a
# non-root user (uid 65532). The binary writes nothing to disk, so the
# container runs with a read-only root filesystem.
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=builder /hadron /usr/local/bin/hadron
COPY migrations /migrations

USER 65532:65532
EXPOSE 18881

ENTRYPOINT ["hadron"]
CMD ["serve"]
