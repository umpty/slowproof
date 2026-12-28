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

On a computer that is also used for other work the processor of the container is not the processor that `/proc/stat` shows, so the lab lays "a busy processor" and "Wi-Fi" over the reading of the link and the processor. Everything else is read from the container.

## Budgets

```sh
for command in "--version" "run" "report -o /tmp/o.html --overwrite"; do
  for i in $(seq 200); do /usr/bin/time -p slowproof $command > /dev/null; done
done
```

with a database that holds 360 invented runs, and the median of the real times.
