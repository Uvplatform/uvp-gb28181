FROM debian:12-slim
RUN apt-get update -o Acquire::Retries=1 && apt-get install -y --no-install-recommends tini iproute2 procps ca-certificates tzdata curl zlib1g && rm -rf /var/lib/apt/lists/*

ARG TARGETARCH
ENV TZ=Asia/Shanghai HOME=/opt/uvp/run UVP_UPGRADE_DEPLOYMENT=docker
WORKDIR /opt/uvp
COPY ${TARGETARCH}/ ./
# Only state is mounted. Binaries and web assets always come from the new image.
RUN set -eu; \
    mkdir -p seed run nginx-temp vendor/zlm/ffmpeg; \
    mv config seed/config; mv vendor/nginx/conf seed/nginx; \
    mv resource/public/uploads seed/uploads; \
    ln -s /data/uvp/config config; ln -s /data/uvp/data data; ln -s /data/uvp/logs logs; \
    ln -s /data/uvp/nginx vendor/nginx/conf; \
    ln -s /data/uvp/uploads resource/public/uploads; \
    ln -s /data/uvp/gb-channel-snapshot resource/public/gb-channel-snapshot; \
    chown 10001:10001 run nginx-temp vendor/zlm/ffmpeg vendor/zlm/www; \
    chmod 755 uvp-gb28181-ctl.sh; \
    test -s resource/public/index.html; test -s resource/baseline/baseline.sql; \
    echo 'AAAAAWdkEAqsuS2AiAAAAwAIAAADAZAgAAAAAWjuDyyLAAABZYiEBL/+963fgU3DKzVrt923T8E=' | base64 -d \
    | LD_LIBRARY_PATH=vendor/zlm/lib vendor/zlm/bin/ffmpeg -v error -f h264 -i pipe:0 -f mjpeg -frames:v 1 -an /tmp/snap.jpg; \
    test -s /tmp/snap.jpg; rm /tmp/snap.jpg
COPY --chmod=755 entrypoint.sh /usr/local/bin/uvp-container
VOLUME ["/data"]
EXPOSE 51000/tcp
STOPSIGNAL SIGTERM
HEALTHCHECK --interval=15s --timeout=8s --start-period=90s --retries=3 CMD ["/usr/local/bin/uvp-container","health"]
ENTRYPOINT ["/usr/bin/tini","--","/usr/local/bin/uvp-container"]
