#!/usr/bin/env bash
# Shared by the scripts of the lab: two containers, a server of the program on one, a link that tc netem makes slow.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
work=$(mktemp -d /tmp/umpty-slowproof-lab.XXXXXX)
network=slowproof-lab
subnet=198.51.100.0/24
server_ip=198.51.100.2
server=sp-lab-server
client=sp-lab-client
days=${LAB_DAYS:-21}
out=${LAB_OUT:-/tmp/umpty-slowproof/lab-out}
mkdir -p "$out"
limits=(--cpus 1.5 --memory 512m --pids-limit 256 --cap-add NET_ADMIN)

cleanup() {
  docker rm -f "$server" "$client" > /dev/null 2>&1 || true
  docker network rm "$network" > /dev/null 2>&1 || true
  docker rmi umpty-slowproof-lab > /dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT

arch=$(docker info --format '{{.Architecture}}')
case "$arch" in
  aarch64 | arm64) goarch=arm64 ;;
  *) goarch=amd64 ;;
esac

CGO_ENABLED=0 GOOS=linux GOARCH=$goarch go build -o "$work/slowproof" ./cmd/slowproof
CGO_ENABLED=0 GOOS=linux GOARCH=$goarch go test -c -tags lab -o "$work/lab.test" ./lab
cp lab/Dockerfile "$work/Dockerfile"
docker build -q -t umpty-slowproof-lab "$work" > /dev/null

docker network create --subnet "$subnet" "$network" > /dev/null
docker run -d --name "$server" --network "$network" --ip "$server_ip" "${limits[@]}" umpty-slowproof-lab sh -c \
  "openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -keyout /key.pem -out /cert.pem -days 2 -subj /CN=lab -addext subjectAltName=IP:$server_ip 2> /dev/null &&
   head -c 24 /dev/urandom | base64 > /token &&
   exec slowproof serve --listen $server_ip:8080 --cert /cert.pem --key /key.pem --token-file /token --max-tests 8" > /dev/null
docker run -d --name "$client" --network "$network" "${limits[@]}" umpty-slowproof-lab sleep infinity > /dev/null
sleep 2
docker cp "$server:/cert.pem" "$work/cert.pem"
docker cp "$server:/token" "$work/token"
docker cp "$work/cert.pem" "$client:/cert.pem"
docker cp "$work/token" "$client:/token"

shape() {
  local extra=${3:-}
  docker exec "$server" tc qdisc replace dev eth0 root netem delay 10ms $extra rate "${1}mbit" limit 20000
  docker exec "$client" tc qdisc replace dev eth0 root netem delay 10ms $extra rate "${2}mbit" limit 20000
}

lab() {
  local output
  output=$(docker exec -e LAB_DB=/data/lab.db -e LAB_SERVER="wss://$server_ip:8080" -e SSL_CERT_FILE=/cert.pem -e LAB_TOKEN=/token "$@" "$client" lab.test -test.run '^TestLab$' 2>&1) || {
    echo "$output" >&2
    return 1
  }
  printf '%s\n' "$output" | grep -v -E '^(PASS|ok)' || true
}

