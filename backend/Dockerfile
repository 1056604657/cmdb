FROM golang:1.25-alpine AS build
RUN --mount=type=bind,target=/src --mount=type=secret,id=build_ca,target=/etc/ssl/certs/ca-certificates.crt --mount=type=tmpfs,target=/go/pkg --mount=type=tmpfs,target=/tmp \
    cd /src && CGO_ENABLED=0 GOCACHE=/tmp/cache go build -tags=nomsgpack -trimpath -o /cmdb .
FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /cmdb /usr/local/bin/cmdb
USER 65532:65532
ENTRYPOINT ["cmdb"]
