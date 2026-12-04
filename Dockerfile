#syntax=docker/dockerfile:1

# Builds natively on the build machine and cross-compiles for the target,
# so `docker buildx build --platform linux/arm64` works for ARM-based QNAPs.
FROM --platform=$BUILDPLATFORM golang:1.25-alpine AS build
ARG TARGETOS
ARG TARGETARCH

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY *.go ./

RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -ldflags '-s -w' -o /glowMarkt

FROM alpine:3.22
RUN apk add --no-cache ca-certificates
COPY --from=build /glowMarkt /glowMarkt
ENTRYPOINT [ "/glowMarkt" ]
