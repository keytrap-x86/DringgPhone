# Asterisk 20 LTS (Ubuntu 24.04 "noble" package, multi-arch: amd64 + arm64).
FROM ubuntu:24.04

ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update \
 && apt-get install -y --no-install-recommends asterisk asterisk-modules asterisk-config gettext-base ca-certificates \
 && (apt-get install -y --no-install-recommends asterisk-core-sounds-en-gsm || true) \
 && (apt-get install -y --no-install-recommends asterisk-moh-opsound-gsm || true) \
 && rm -rf /var/lib/apt/lists/*

COPY asterisk/ /opt/asterisk-templates/
COPY entrypoint.sh /entrypoint.sh
RUN chmod +x /entrypoint.sh

EXPOSE 5060/udp 5060/tcp 5061/tcp 10000-10099/udp
ENTRYPOINT ["/entrypoint.sh"]
