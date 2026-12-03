# syntax=docker/dockerfile:1
FROM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY vendor ./vendor
COPY cmd ./cmd
COPY internal ./internal
COPY web ./web
ARG VERSION=dev
ARG COMMIT=unknown
RUN CGO_ENABLED=0 GOOS=linux go build -mod=vendor -trimpath \
  -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
  -o /out/observatory ./cmd/observatory

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/observatory /observatory
EXPOSE 8090
USER nonroot:nonroot
ENTRYPOINT ["/observatory"]
