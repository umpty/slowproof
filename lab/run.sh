#!/usr/bin/env bash
# Runs three weeks of simulated days against a server of its own, over a link that tc netem makes slow.
set -euo pipefail

cd "$(dirname "$0")/.."
work=$(mktemp -d /tmp/umpty-slowproof-lab.XXXXXX)
network=slowproof-lab
subnet=10.77.31.0/24
server_ip=10.77.31.2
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
docker run -d --name "$server" --network "$network" --ip "$server_ip" "${limits[@]}" umpty-slowproof-lab \
  slowproof serve --listen "$server_ip:8080" --max-tests 8 > /dev/null
docker run -d --name "$client" --network "$network" "${limits[@]}" umpty-slowproof-lab sleep infinity > /dev/null
sleep 1

shape() {
  docker exec "$server" tc qdisc replace dev eth0 root netem delay 10ms rate "${1}mbit" limit 20000
  docker exec "$client" tc qdisc replace dev eth0 root netem delay 10ms rate "${2}mbit" limit 20000
}

lab() {
  local output
  output=$(docker exec -e LAB_DB=/data/lab.db -e LAB_SERVER="ws://$server_ip:8080" "$@" "$client" lab.test -test.run '^TestLab$' 2>&1) || {
    echo "$output" >&2
    return 1
  }
  printf '%s\n' "$output" | grep -v -E '^(PASS|ok)' || true
}

docker exec "$client" mkdir -p /data
now=$(date -u -d '2027-03-01 00:01:00' +%FT%TZ 2> /dev/null || echo 2027-03-01T00:01:00Z)
lab -e LAB_CMD=setup -e LAB_NOW="$now" > /dev/null

for ((day = 0; day < days; day++)); do
  date=$(date -u -j -v+"${day}"d -f %Y-%m-%d 2027-03-01 +%F 2> /dev/null || date -u -d "2027-03-01 +${day} days" +%F)
  now="${date}T00:00:00Z"
  case $day in
    5) scenario=wifi ;;
    9) scenario=cpu ;;
    12) scenario=traffic ;;
    15) scenario=down ;;
    17) continue ;;
    19) scenario=killed ;;
    *) scenario=normal ;;
  esac
  while true; do
    moment=$(lab -e LAB_CMD=next -e LAB_NOW="$now")
    [ "$moment" = none ] && break
    hour=$((10#$(echo "$moment" | cut -c12-13)))
    kind=$scenario
    down=100
    up=20
    if [ "$scenario" = normal ] && [ "$hour" -ge 19 ] && [ "$hour" -lt 23 ]; then
      kind=evening
      down=40
    fi
    shape "$down" "$up"
    if [ "$scenario" = down ]; then docker stop "$server" > /dev/null; fi
    now=$(date -u -j -v+2M -f %FT%TZ "$moment" +%FT%TZ 2> /dev/null || date -u -d "$moment + 2 minutes" +%FT%TZ)
    if [ "$scenario" = killed ]; then
      lab -e LAB_CMD=step -e LAB_SLOT="$moment" -e LAB_NOW="$now" -e LAB_SCENARIO="$kind" -e LAB_DOWN="$down" -e LAB_UP="$up" > /dev/null &
      sleep 4
      docker exec "$client" pkill -9 -f lab.test || true
      wait || true
    else
      lab -e LAB_CMD=step -e LAB_SLOT="$moment" -e LAB_NOW="$now" -e LAB_SCENARIO="$kind" -e LAB_DOWN="$down" -e LAB_UP="$up" > /dev/null
    fi
    if [ "$scenario" = down ]; then docker start "$server" > /dev/null; sleep 1; fi
  done
  echo "day $((day + 1)) of $days: $scenario"
done

lab -e LAB_CMD=report -e LAB_NOW="2027-03-22T00:01:00Z" > /dev/null
docker cp "$client:/data/report.html" "$out/report.html"
docker cp "$client:/data/all.csv" "$out/all.csv"
echo "report and table in $out"
lab -e LAB_CMD=verify
