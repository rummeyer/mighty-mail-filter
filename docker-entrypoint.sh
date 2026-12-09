#!/bin/sh
# The first start: a configuration with nothing in it yet — all is set on the web interface.
set -e
if [ ! -f /data/config.yaml ]; then
  printf 'web:\n  listen: ":8596"\n' > /data/config.yaml
fi
exec /app/mighty-mail-filter --config /data/config.yaml "$@"
