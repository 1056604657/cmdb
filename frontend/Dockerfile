FROM node:24-alpine AS build
RUN --mount=type=bind,target=/src --mount=type=tmpfs,target=/work --mount=type=secret,id=build_ca \
    set -eu; cp -R /src/. /work/; cd /work; \
    if [ -f /run/secrets/build_ca ]; then export NODE_EXTRA_CA_CERTS=/run/secrets/build_ca; fi; \
    npm ci --cache /work/.npm --no-audit --no-fund && npm run build && cp -R dist /dist
FROM nginx:alpine
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /dist/ /usr/share/nginx/html/
