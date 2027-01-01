#!/bin/sh
set -eu

container=$(docker run -d --stop-timeout 10 -p 127.0.0.1::8080 \
    -e GATEWAY_PROVIDER_ORIGIN=http://provider.invalid "$1")
trap 'docker logs "$container"; docker rm -f "$container" >/dev/null' EXIT
addr=$(docker port "$container" 8080/tcp)

for probe in healthz readyz; do
    response=$(curl -fsS --retry 5 --retry-connrefused --retry-delay 1 --max-time 3 "http://$addr/$probe")
    test "$response" = ok
done

docker stop "$container" >/dev/null
test "$(docker inspect -f '{{.State.ExitCode}}' "$container")" = 0
