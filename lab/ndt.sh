#!/usr/bin/env bash
# Runs the client against the real server of M-Lab, in one container, and compares it with the official client on
# links that tc netem makes slow. Nothing leaves the container. It needs Docker and takes a few minutes.
set -euo pipefail

cd "$(dirname "$0")/.."
container=sp-ndt-lab
speeds=${NDT_SPEEDS:-"10 100 900"}

cleanup() {
  docker rm -f "$container" > /dev/null 2>&1 || true
}
trap cleanup EXIT

docker run -d --name "$container" --cpus 2 --memory 1500m --pids-limit 512 --cap-add NET_ADMIN golang:1.27-trixie sleep 3600 > /dev/null
docker exec "$container" bash -c '
  apt-get update -qq > /dev/null && apt-get install -y -qq iproute2 > /dev/null 2>&1
  git clone -q https://github.com/m-lab/ndt-server /tmp/ndt-server && git -C /tmp/ndt-server checkout -q b0588be
  (cd /tmp/ndt-server && go build -o /usr/local/bin/ndt-server .)
  go install github.com/m-lab/ndt7-client-go/cmd/ndt7-client@v0.10.1
  mkdir -p /tmp/sp'
COPYFILE_DISABLE=1 tar -cf - cmd internal go.mod go.sum | docker exec -i "$container" tar -xf - -C /tmp/sp 2> /dev/null

for speed in $speeds; do
  docker exec "$container" tc qdisc replace dev lo root netem delay 5ms rate "${speed}mbit" limit 20000
  echo "link of ${speed} Mbit/s"
  docker exec -e NDT_SERVER=/usr/local/bin/ndt-server -e NDT_CLIENT=/go/bin/ndt7-client -e NDT_COMPARE=1 "$container" \
    bash -c 'cd /tmp/sp && go test -tags ndtserver -count=1 -v -run "TestAgainstTheOfficialClient|TestRealNdtServer" ./internal/ndt7' | grep -E "^(---|ok|FAIL|\s+ndtserver_test.go)"
done
