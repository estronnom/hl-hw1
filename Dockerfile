FROM golang:1.24-alpine AS build

WORKDIR /src

COPY go.mod go.sum ./

RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .

ARG APP

RUN --mount=type=cache,target=/go/pkg/mod  \
    CGO_ENABLED=0 go build -trimpath -o /app "./cmd/${APP}"

FROM alpine:3.21

RUN addgroup -S app && adduser -S -G app app

USER app

COPY --from=build /app /app

ENTRYPOINT ["/app"]
