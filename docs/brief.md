# Brief

| Field | Value |
|---|---|
| Size | application |
| Blueprint | [cli.md](https://github.com/umpty/handbook/blob/main/blueprints/cli.md), with a timer and no web server |
| Stack | go |
| Owner | ssl |

## Problem

A provider that is told that the connection is slow answers that the Wi-Fi, the computer, a download at home or the test server is the cause. One speed test proves nothing against that, and nobody keeps measuring for weeks by hand. The tools that do measure for weeks keep a graph, not a statement that holds up: they do not say which results could be the connection and which could be something else, they leave failed tests out of the picture, and they do not put the three speeds of the contract next to the results.

## Users

People with a fixed line (cable, fibre, DSL) who think it is slower than the contract and want to bring the provider a report. They can use a terminal, a timer and a cable. A consumer organisation may use the report to see what a member measured.

## Prior art

Tried on loopback in a container with a made slow link (`tc netem`, 100 Mbit/s, 10 ms): the M-Lab `ndt-server` with its `ndt7-client-go` v0.10.1. The others were read, not run: Speedtest Tracker needs the Ookla servers and a PHP server, and the tests here may not use the connection of this computer.

| Tool | Used or read | Gets right | Gets wrong | We take |
|---|---|---|---|---|
| ndt7-client-go v0.10.1 with ndt-server | Used | The protocol, one connection, the numbers of the server. Open data | Takes 10 s per direction whatever the speed. A refused connection prints "complete" and 0.0 Mbit/s with no error. Prints the client address in its output. The final figure fell from 95 to 78 Mbit/s on the last sample of a steady link. Stores nothing, no schedule, no report. The server writes the client address into every file | The protocol and its data format |
| Speedtest Tracker 1.15.3 | Read | Schedule, graphs, messages, API | A server with a container. No report. Open wishes for averages, for the share of time under a threshold and for failed tests in the graph | The wish list as the contents of the report |
| Breitbandmessung | Read | The only measurement that counts in Germany | Germany only, by hand, two weeks | Its rules as a model for the three speeds |
| LibreSpeed CLI 1.0.15 | Read | Works against a server of your own | One measurement | The idea of a server of your own |
| Ookla CLI | Read | Most servers | Closed, its terms restrict use | Nothing |

## What makes this one worth using

It makes the report that a provider cannot wave away, and says what it does not show:

1. Every result is put in exactly one group by rules that were written before measuring, that never look at the speed, and that stand in the report: counted, set aside (Wi-Fi, VPN, a link slower than the contract, a busy processor, other traffic, something that could not be read), failed, not measured (the computer slept, the limit of data, the server refused) or outside the plan. The groups add up to the runs. The table with every run holds all of them.
2. What was measured is separated from what the measurement cannot know. The counted results come from a cable of known speed with a quiet computer. What can still be the cause is named: the test server, the cable and router at home, the provider.
3. It measures seldom and short, at random moments over the whole day, and says how much data it uses before it starts. A limit per month is enforced.
4. Nothing leaves the computer without a question: no test server of M-Lab is asked before the user agreed in writing that M-Lab publishes the public address, and the report holds no address, Wi-Fi name, computer name or place, and lists what it holds.

## Stack

Go: one static binary that is both the client and a small test server, a network tool ([stack.md](https://github.com/umpty/handbook/blob/main/stack.md), step 3). The ndt7 client is written here with `github.com/coder/websocket`, not taken from `ndt7-client-go`, because the tool has to stop a test at a byte limit, time the phases itself and refuse a server that is not encrypted. Rust was not needed: nothing here is at the edge of speed. SQLite comes from `modernc.org/sqlite`, which needs no cgo.

## Scope

- `contract`: the three speeds of each direction, and the use of data that follows from them.
- `server`: a server of your own, or M-Lab after agreement. `serve`: the server of your own.
- `limits`: tests a day, seconds, connections, data a month.
- `run`: what is due, from a timer. `timer`: the file for systemd, launchd or cron.
- `status`, and `report` as one page that prints well, in English, Dutch or German, with SVG graphs, and a table of every measurement.
- A second method with several connections, to a server of your own.

## Non goals

- A dashboard, a comparison of providers, legal advice, sending the complaint.
- Certification: the report says it is not a certified measurement.
- Measuring over Wi-Fi as proof, or telling Wi-Fi apart on Windows.
- Mobile connections.

## Updates

The umpty installer or Homebrew, as the README says. The database is one file with a version number; a database from a newer program is refused, and nothing is migrated yet because there is one version.

## Budgets

On the reference machine, an Apple M4 Max, quiet.

| Budget | Target | Measured by |
|---|---|---|
| Start of `--version`, median of 200 runs | under 50 ms | the loop in CONTRIBUTING.md |
| `run` when nothing is due, median of 200 runs | under 100 ms | the same loop |
| `report` of 360 runs | under 500 ms | the same loop |
| Data of one test | at most the cap printed by `contract` | `TestByteCapStopsATestEarly` and `TestDataLimitIsCountedAndKept` |

## Entry points

| Input | Defended against |
|---|---|
| Arguments | Parsed into types. A name or a value that holds control characters is written out before it is shown. Dates, sizes, speeds and languages are checked first |
| The database file | Made for its owner alone, made again closed to others when opened. A newer version, a file that is no database and a contract that is missing are refused |
| The answer of M-Lab to the locate request | Limited in size, only `wss` addresses, `ws` only for this computer and private networks, the first of up to four servers that accepts the test |
| The test server | Frames limited in size, the time of a test limited, tests at the same time limited, nothing is taken before the token is right, a page of another site cannot start a test |
| The test server as a program | Binds to this computer unless a token and a certificate are given |
| The token file | Never an option on the command line, limited in size, never written to the database or an error message |
| The files of the system (`/proc`, `/sys`, `route`, `netstat`, `top`, `ifconfig`) | Read with fixed paths and fixed programs, an empty environment, a limit on the output. A name of an interface that could be a path is refused |
| Paths for the timer files | Control characters refused, quoted for systemd, launchd (XML) and cron |
| Output files | Written next to the name and moved into place, not over a file that exists unless asked |

## Deviations

None from the blueprint. The tool writes one file of its own (the database) and the files the user names for the report.

## Done

- `make check` passes and the repository checks pass.
- A lab of two containers runs three weeks of simulated days over a link made slow with `tc netem`, with a Wi-Fi day, a busy computer, other traffic, a server that is down, a computer that sleeps and a program killed with signal 9, and the report says what each day was.
- The README was followed in a clean container.
- The report was looked at in WebKit and Chromium at 390, 1024 and 1440 pixels, light and dark.
