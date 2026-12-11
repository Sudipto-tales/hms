# syntax=docker/dockerfile:1
# Targets: dev (live reload, used by docker-compose.yml) · api / worker (production images)

FROM golang:1.27-alpine AS dev
RUN go install github.com/air-verse/air@v1.67.5
WORKDIR /src
CMD ["air", "-c", ".air.toml"]

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/api ./cmd/api \
 && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/worker ./cmd/worker \
 && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/hms ./cmd/hms

FROM gcr.io/distroless/static-debian12:nonroot AS api
COPY --from=build /out/api /api
COPY --from=build /out/hms /hms
COPY migrations /migrations
USER nonroot
EXPOSE 8080
ENTRYPOINT ["/api"]

FROM gcr.io/distroless/static-debian12:nonroot AS worker
COPY --from=build /out/worker /worker
USER nonroot
ENTRYPOINT ["/worker"]
