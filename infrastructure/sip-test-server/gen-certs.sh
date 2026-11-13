#!/usr/bin/env bash
# Creates a throwaway CA + server cert (SAN: localhost, 127.0.0.1) in ./certs (git-ignored).
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p certs && cd certs
openssl genrsa -out ca.key 2048 2>/dev/null
openssl req -x509 -new -key ca.key -sha256 -days 825 -subj "/CN=Dringg Test CA" -out ca.crt
openssl genrsa -out server.key 2048 2>/dev/null
openssl req -new -key server.key -subj "/CN=localhost" -out server.csr
cat > server.ext <<EXT
subjectAltName=DNS:localhost,IP:127.0.0.1,IP:::1
extendedKeyUsage=serverAuth
keyUsage=digitalSignature,keyEncipherment
basicConstraints=CA:FALSE
EXT
openssl x509 -req -in server.csr -CA ca.crt -CAkey ca.key -CAcreateserial -days 825 -sha256 -extfile server.ext -out server.crt 2>/dev/null
rm -f server.csr server.ext ca.srl
chmod 600 *.key
echo "Certs written to $(pwd) (CA: ca.crt)"
