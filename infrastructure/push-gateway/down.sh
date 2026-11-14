#!/usr/bin/env bash
# Stops the gateway. The device token stays in the docker volume dringg-push-gateway-state.
cd "$(dirname "$0")" && docker compose down --remove-orphans
