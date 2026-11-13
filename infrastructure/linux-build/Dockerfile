# Linux build/test environment for the native core. Same base and packages as
# the Ubuntu job in .github/workflows/core.yml, plus the tools the PJSIP build
# script needs (curl, ca-certificates, perl, python3, make, coreutils' sha256sum).
# No source is copied in: the repo is bind-mounted at /src at run time.
FROM ubuntu:24.04
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update \
 && apt-get install -y --no-install-recommends \
      ninja-build pkg-config libssl-dev libopus-dev libasound2-dev uuid-dev libsqlite3-dev \
      cmake g++ gcc make \
      curl ca-certificates perl python3 git file \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /src
