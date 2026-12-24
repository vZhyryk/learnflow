FROM postgres:17-alpine

# Alpine ships the MinIO client as mcli; the scripts call it mc.
RUN apk add --no-cache bash minio-client \
    && ln -s /usr/bin/mcli /usr/local/bin/mc

COPY backup.sh    /usr/local/bin/backup.sh
COPY restore.sh   /usr/local/bin/restore.sh
COPY entrypoint.sh /entrypoint.sh

RUN chmod +x /usr/local/bin/backup.sh /usr/local/bin/restore.sh /entrypoint.sh

ENTRYPOINT ["/entrypoint.sh"]
