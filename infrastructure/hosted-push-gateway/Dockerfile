FROM ubuntu:24.04
ENV DEBIAN_FRONTEND=noninteractive PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1
RUN apt-get update \
 && apt-get install -y --no-install-recommends asterisk asterisk-modules python3 python3-venv ca-certificates socat \
 && rm -rf /var/lib/apt/lists/* \
 && python3 -m venv /opt/dringg/venv \
 && mkdir -p /opt/dringg/hosted /var/lib/dringg /run/dringg \
 && chown -R asterisk:asterisk /var/lib/dringg /run/dringg
COPY requirements.txt /opt/dringg/hosted/
RUN /opt/dringg/venv/bin/pip install --no-cache-dir -r /opt/dringg/hosted/requirements.txt
COPY *.py /opt/dringg/hosted/
COPY asterisk/ /opt/dringg/hosted/asterisk/
RUN chmod 755 /opt/dringg/hosted/call_worker.py
ENV PATH="/opt/dringg/venv/bin:${PATH}"
USER asterisk
WORKDIR /var/lib/dringg
ENTRYPOINT ["python3", "/opt/dringg/hosted/entrypoint.py"]
