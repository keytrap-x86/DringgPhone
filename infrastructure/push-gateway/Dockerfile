# DringgPhone push gateway (ADR 0014, option A): Asterisk 20 LTS from Ubuntu 24.04 plus a small
# shell push sender (curl HTTP/2 + openssl ES256 JWT). No secrets in the image: gateway.env,
# the APNs key and the TLS certificate are mounted at run time (see docker-compose.yml).
FROM ubuntu:24.04

ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update \
 && apt-get install -y --no-install-recommends asterisk asterisk-modules curl openssl jq ca-certificates \
 && rm -rf /var/lib/apt/lists/* \
 # Keep only the package's asterisk.conf (directory layout); every other config is ours.
 && find /etc/asterisk -mindepth 1 ! -name asterisk.conf -exec rm -rf {} + \
 && mkdir -p /etc/asterisk/keys /var/run/asterisk /var/lib/dringg /run/dringg /opt/dringg/templates /opt/dringg/scripts \
 && chown -R asterisk:asterisk /etc/asterisk /var/lib/asterisk /var/spool/asterisk /var/log/asterisk \
      /var/run/asterisk /var/lib/dringg /run/dringg \
 && chmod 700 /etc/asterisk /var/lib/dringg /run/dringg

COPY asterisk/ /opt/dringg/templates/
COPY scripts/ /opt/dringg/scripts/
COPY entrypoint.sh /opt/dringg/entrypoint.sh
RUN chmod 755 /opt/dringg/entrypoint.sh /opt/dringg/scripts/* && chmod 644 /opt/dringg/templates/*

# Asterisk and every helper run as the unprivileged "asterisk" user from the Ubuntu package.
USER asterisk
WORKDIR /var/lib/dringg
VOLUME ["/var/lib/dringg"]
# 5061/tcp: SIP over TLS for the phone. RTP range: set by RTP_PORT_START/END in gateway.env.
EXPOSE 5061/tcp
ENTRYPOINT ["/opt/dringg/entrypoint.sh"]
