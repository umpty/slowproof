FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends iproute2 procps openssl && rm -rf /var/lib/apt/lists/*
COPY slowproof lab.test /usr/local/bin/
