# syntax=docker/dockerfile:1

FROM golang:1.27-alpine AS build

ARG VERSION=0.1.0
ARG COMMIT=dev
ARG BUILD_DATE=unknown

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 go build -trimpath \
      -ldflags "-s -w \
        -X github.com/olhy-services/olhy-gateway/internal/version.Version=${VERSION} \
        -X github.com/olhy-services/olhy-gateway/internal/version.Commit=${COMMIT} \
        -X github.com/olhy-services/olhy-gateway/internal/version.BuildDate=${BUILD_DATE}" \
      -o /out/olhy-gateway ./cmd/gateway

RUN CGO_ENABLED=0 go build -trimpath \
      -ldflags "-s -w" \
      -o /out/olhyctl ./cmd/olhyctl

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build --chown=nonroot:nonroot /out/olhy-gateway /usr/local/bin/olhy-gateway
COPY --from=build --chown=nonroot:nonroot /out/olhyctl /usr/local/bin/olhyctl
COPY --from=build --chown=nonroot:nonroot config/gateway.docker.yaml /data/gateway.yaml

WORKDIR /data
VOLUME ["/data"]

EXPOSE 8080 8001

USER nonroot:nonroot

ENTRYPOINT ["/usr/local/bin/olhy-gateway"]
CMD ["-config", "/data/gateway.yaml"]
