# syntax=docker/dockerfile:1
FROM golang:1.22-bookworm AS build
WORKDIR /workspace
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY docs docs
COPY internal internal
COPY pkg pkg
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o siakad-backend ./cmd/restapi \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o siakad-admin ./cmd/admin

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates tzdata \
  && rm -rf /var/lib/apt/lists/* \
  && useradd --system --uid 10001 siakad
WORKDIR /app
COPY --from=build /workspace/siakad-backend /app/siakad-backend
COPY --from=build /workspace/siakad-admin /app/siakad-admin
COPY config-template.yaml /app/config.yaml
USER siakad
EXPOSE 8080
ENTRYPOINT ["/app/siakad-backend"]
