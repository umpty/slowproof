#!/usr/bin/env bash
# Runs three weeks of simulated days against a server of its own, over a link that tc netem makes slow.
set -euo pipefail
source "$(dirname "$0")/common.sh"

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
    if [ "$scenario" = down ]; then docker pause "$server" > /dev/null; fi
    now=$(date -u -j -v+2M -f %FT%TZ "$moment" +%FT%TZ 2> /dev/null || date -u -d "$moment + 2 minutes" +%FT%TZ)
    if [ "$scenario" = killed ]; then
      lab -e LAB_CMD=step -e LAB_SLOT="$moment" -e LAB_NOW="$now" -e LAB_SCENARIO="$kind" -e LAB_DOWN="$down" -e LAB_UP="$up" > /dev/null &
      sleep 4
      docker exec "$client" pkill -9 -f lab.test || true
      wait || true
    else
      lab -e LAB_CMD=step -e LAB_SLOT="$moment" -e LAB_NOW="$now" -e LAB_SCENARIO="$kind" -e LAB_DOWN="$down" -e LAB_UP="$up" > /dev/null
    fi
    if [ "$scenario" = down ]; then docker unpause "$server" > /dev/null; sleep 1; fi
  done
  echo "day $((day + 1)) of $days: $scenario"
done

lab -e LAB_CMD=report -e LAB_NOW="2027-03-22T00:01:00Z" > /dev/null
docker exec "$client" sh -c "ip link add wg0 type dummy && ip link set wg0 up && ip addr add 10.9.0.2/24 dev wg0 && ip route add $server_ip/32 dev wg0 src 10.9.0.2"
tunnel=$(lab -e LAB_CMD=route)
echo "route to the server through a tunnel: $tunnel"
[ "$tunnel" = "wg0 vpn false" ] || { echo "the tunnel was not seen" >&2; exit 1; }
docker exec "$client" sh -c "ip route del $server_ip/32 && ip link del wg0"
docker cp "$client:/data/report.html" "$out/report.html"
docker cp "$client:/data/all.csv" "$out/all.csv"
echo "report and table in $out"
lab -e LAB_CMD=verify
