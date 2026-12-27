# One image for every device of test/lan/compose.yaml: the ledger LAN test, plus iptables for the firewalled one.
# Same Go as go.mod's toolchain and same Debian release in both stages: the test binary links glibc (CGO sqlite).
FROM golang:1.27-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY internal/ledger internal/ledger
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go test -c -race -tags lan -o /lan.test ./internal/ledger/

FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends iptables && rm -rf /var/lib/apt/lists/*
COPY --from=build /lan.test /lan.test
ENTRYPOINT ["/lan.test", "-test.run=TestLAN", "-test.v", "-test.timeout=3m"]
