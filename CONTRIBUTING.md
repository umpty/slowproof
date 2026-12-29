# Contributing

This project follows the [umpty handbook](https://github.com/umpty/handbook). Read `process.md` there before the first change.

```sh
make check
```

runs the lint, tests and audit of CI. `make fmt` formats. A change is ready when `make check` passes.

## Requirements

- [Go](https://go.dev/dl/); the toolchain is pinned in `.go-version` and `make` fetches it
- make and `jq`
- A C compiler, which the race detector needs on Linux and Windows
- `make setup` installs the remaining tools into `.tools`

## The lab

`lab/run.sh` runs three weeks of simulated days in two containers over a link that `tc netem` makes slow: the server of this program in one, the client in the other, each with at most 1.5 processors and 512 MB. The calendar is simulated and the transfers are real. Days with Wi-Fi, a busy processor, other traffic, a server that is down, a computer that sleeps and a program killed with signal 9 follow, and the script checks every run against what was done to the link. It needs Docker and takes about ten minutes. Run it by hand, at low priority, one at a time: it is not part of `make check`.

A container reads `/proc/stat` of the machine that holds it, which is busy with other work, so the lab lays the processor ("quiet", or "busy" on its day) and "Wi-Fi" over the reading. Everything else is read from the container.

## Budgets

```sh
for command in "--version" "run" "report -o /tmp/o.html --overwrite"; do
  for i in $(seq 200); do /usr/bin/time -p slowproof $command > /dev/null; done
done
```

with a database that holds 360 invented runs, and the median of the real times.

## The real server of M-Lab

`lab/ndt.sh` builds the real `ndt-server` and the official `ndt7-client` in a container, makes the link slow with `tc netem` at 10, 100 and 900 Mbit/s, and wants this client within 5 % of the official one in both directions. Nothing leaves the container. The part that does not need `tc` also runs in CI (`.github/workflows/ndt-server.yml`): `go test -tags ndtserver -run TestRealNdtServer ./internal/ndt7` with `NDT_SERVER` naming the built server.

`lab/margin.sh` measures how many bytes the interface counts for each byte of payload on links that lose 0, 1, 3 and 5 % of the packets. It prints both the card against the payload and the card against the count of the system for the connections of the test. The allowance without that count (`judge.AllowancePercent`) comes from the first: 1.08 to 1.39 times the payload were seen, so it is 40 %. The allowance with the count (`judge.WireAllowancePercent`) comes from the second.
