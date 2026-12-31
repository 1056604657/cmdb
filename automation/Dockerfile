ARG BACKEND=cmdb-backend:local
FROM ${BACKEND} AS api
FROM python:3.12-alpine@sha256:3ed2b2d6f92e4b4fce1ae0ea0e6759f05799626387ec288962e947565ab7d3dc
RUN --mount=type=bind,target=/src \
    --mount=type=bind,from=api,source=/usr/local/bin,target=/binaries \
    --mount=type=secret,id=build_ca,target=/etc/ssl/certs/ca-certificates.crt \
    apk add --no-cache openssh-client && \
    pip install --cert /etc/ssl/certs/ca-certificates.crt --only-binary=:all: --no-cache-dir -r /src/ansible/requirements.txt && \
    addgroup -g 65532 runner && adduser -D -H -u 65532 -G runner -h /tmp runner && \
    cp /binaries/cmdb /usr/local/bin/cmdb && mkdir -p /opt/cmdb && cp -R /src/ansible/playbooks /opt/cmdb/ && \
    mkdir -p /opt/cmdb/jobs /opt/cmdb/callbacks && chown 65532:65532 /opt/cmdb/jobs && \
    cp /src/play.py /opt/cmdb/ && cp /src/cmdb_results.py /opt/cmdb/callbacks/ && \
    chmod 0555 /usr/local/bin/cmdb && chmod -R a+rX /opt/cmdb
USER 65532:65532
ENTRYPOINT ["cmdb", "automation-worker"]
