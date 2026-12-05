# Stopgap: greenmask/greenmask:v0.2.26 ships PostgreSQL clients 11–18, and the sample database runs 19.
# Adds postgresql-client-19 from PGDG, which the image already has as a source, and an entrypoint that
# drops one repeated warning (see greenmask-entrypoint.sh).
# TODO: drop this image, and the build sections that use it, once a greenmask release installs postgresql-client-19.
ARG GREENMASK_IMAGE=greenmask/greenmask:v0.2.26
FROM ${GREENMASK_IMAGE}
USER root
RUN apt-get update \
    && apt-get install --no-install-recommends --no-install-suggests -y postgresql-client-19 \
    && rm -rf /var/lib/apt/lists/*
COPY --chmod=755 greenmask-entrypoint.sh /usr/local/bin/greenmask-entrypoint.sh
USER greenmask:greenmask
ENTRYPOINT ["greenmask-entrypoint.sh"]
