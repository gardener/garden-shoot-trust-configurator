# SPDX-FileCopyrightText: Contributors to the Gardener project
#
# SPDX-License-Identifier: Apache-2.0

############# builder
FROM golang:1.27.4@sha256:6c84d962396dfb090cedb41e7ec9e9f979888641bb159a317a2bcb11c4f99bd5 AS builder

ARG TARGETARCH
WORKDIR /go/src/github.com/gardener/garden-shoot-trust-configurator

# Copy go mod and sum files
COPY go.mod go.sum ./
# Download all dependencies. Dependencies will be cached if the go.mod and go.sum files are not changed
RUN go mod download

COPY . .

ARG EFFECTIVE_VERSION
RUN make install EFFECTIVE_VERSION=$EFFECTIVE_VERSION

############# garden-shoot-trust-configurator
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5 AS garden-shoot-trust-configurator
WORKDIR /

COPY --from=builder /go/bin/garden-shoot-trust-configurator /garden-shoot-trust-configurator
ENTRYPOINT ["/garden-shoot-trust-configurator"]
