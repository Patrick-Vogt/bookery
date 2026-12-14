FROM node:26-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.26-alpine AS server
WORKDIR /src
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /bookery ./cmd/bookery

FROM debian:trixie-slim
# Poppler renders PDF covers. Calibre converts MOBI, AZW, AZW3 and FB2; it is
# large, so build with --build-arg WITH_CALIBRE=0 if you only use EPUB and PDF.
ARG WITH_CALIBRE=1
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates poppler-utils \
 && if [ "$WITH_CALIBRE" = 1 ]; then apt-get install -y --no-install-recommends calibre; fi \
 && rm -rf /var/lib/apt/lists/* \
 && useradd -m -u 1000 bookery && mkdir /data /import && chown bookery /data
COPY --from=server /bookery /usr/local/bin/bookery
COPY --from=web /web/out /srv/web
ENV BOOKERY_DATA_DIR=/data BOOKERY_WEB_DIR=/srv/web BOOKERY_IMPORT_DIR=/import
USER bookery
EXPOSE 8080
VOLUME /data
ENTRYPOINT ["bookery"]
