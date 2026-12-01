# syntax=docker/dockerfile:1
# Build
# Go version: keep in sync with the `go` directive in go.mod and setup-go in
# .github/workflows/build-development.yml and build-tagged-master.yml. Raising
# the go directive also raises it for every module that imports device-store
# (sdup-lib, sdup-converter-hue, sdup-converter-dirigera), whose Dockerfiles
# and workflows then need the same bump.
FROM --platform=$BUILDPLATFORM docker.io/golang:1.26-alpine AS builder
ARG TARGETOS TARGETARCH
WORKDIR /workspace
COPY . .
# We must run with CGO_ENABLED=0 because otherwise the alpine container wont be able to launch it unless we install more packages
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -o device-store-api

FROM alpine:latest
WORKDIR /root/
COPY --from=builder /workspace/device-store-api ./
EXPOSE 8080
CMD ["./device-store-api"]