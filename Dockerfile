FROM golang:1.27.4-trixie@sha256:0265811751813d84b20ece57dc7af6c2f9832595c5e8dc3d138f05aca9f9bf28 AS build
WORKDIR /src
ENV CGO_ENABLED=0

COPY go.mod ./
COPY internal/ ./internal/
COPY cmd/ ./cmd/
RUN go test ./... && go build -trimpath -o /oci-whiteout-replay ./cmd/oci-whiteout-replay

FROM scratch
COPY --from=build /oci-whiteout-replay /oci-whiteout-replay
USER 65532:65532
ENTRYPOINT ["/oci-whiteout-replay"]
