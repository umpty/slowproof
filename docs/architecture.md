# Architecture

## Context

A timer calls `slowproof run` every fifteen minutes. The program decides itself whether a test is due. A test talks to one server over an ndt7 connection (a server of the user's own, or M-Lab after agreement) and reads the link, the processor and the counters of the interface of the computer. Everything is kept in one SQLite file. `report` reads the file and writes one page and a table.

## Components

| Component | Responsible for | May depend on |
|---|---|---|
| `record` | The values passed around, and parsing and writing of speeds and sizes | nothing |
| `plan` | The random moments of a day, from a seed and the date | nothing |
| `judge` | The groups, the reasons, and the statistics. Never looks at a speed to decide a group | `record` |
| `store` | The file: contract, settings, plan, runs | `record` |
| `around` | The link, the processor and the counters, one reader for each system | `record` |
| `ndt7` | The client, the server and the locate request | `record` |
| `measure` | One call: catch up with the plan, keep to the limits, find the route, read, test, store | `around`, `ndt7`, `judge`, `plan`, `record`, `store` |
| `report` | The page, the graphs, the table, the three languages | `judge`, `record` |
| `timer` | The files for systemd, launchd and cron | nothing |
| `cli` | Arguments, output, exit codes | all of the above |
| `invent` | Invented months, for tests | `record` |

## Concurrency

A call of `run` is one process. Inside it, a test with several connections starts one goroutine for each, owned by an `errgroup`; an upload has one more that reads the reports of the server. The server runs one goroutine for each test, and a counter of tests at the same time. Two processes at once are kept apart by the database: a planned moment is taken by an update that only one of them wins.

## Data

One SQLite file, `slowproof.db`, in `XDG_DATA_HOME` (or the library directory of macOS, or `LOCALAPPDATA`), or where `--db` or `SLOWPROOF_DB` says. Mode 0600, in a directory of 0700. `PRAGMA user_version` is the version of the layout (1). Tables: `meta` (settings as one JSON value, the seed of the plan), `contract` (every contract ever set), `slot` (the planned moments of each day and what became of them), `run` (every run: the numbers, the surroundings and why it ended as it did). Speeds are bit/s, contract speeds kbit/s, an unknown number is -1, never 0.

## Flows

1. `run`: read the contract and the settings, refuse without a server or, for M-Lab, without agreement. Close runs that never finished. Plan every day from the last planned day to today and record planned moments older than 30 minutes as not measured. Take a due moment (an update that fails when someone else took it). Check the data of the month and the tests of the day. For M-Lab, ask where to test (a failure of the connection itself is a failed run, an answer that is no is not measured). Find the interface that carries the connection to the server, read its link, watch it for 1.5 s, connect, download, upload, watch again, and write the run, also when a step failed. The counters of the interface during the test are compared with what the system counted for the connections of the test itself (the kernel's own TCP count read when each connection closes, resent packets included) plus 5 %; where the system gives no such count, with what the test carried plus an allowance of 40 %, measured in the lab with 0 to 5 % of the packets lost. A call that finds the clock jumped during the test records not measured whatever else happened: the computer slept.
2. `report`: read the runs of the period, refuse a period of two contracts, judge every run, count the groups, compute the statistics of the counted runs, write the page and the table.

## Threats

| Asset | Entry point | Trust boundary | Threat | Defence |
|---|---|---|---|---|
| The public address of the user | M-Lab, the locate request | The network | It is published without the user knowing | Nothing is asked of M-Lab before the user agreed; the agreement is stored with a date |
| The report | The file that is handed to a provider | The disk to the provider | It names the user | No address, Wi-Fi name, computer name, user name or place; the server host only on request; the page says what it holds |
| The data limit of the user | The tests | The network | The tool uses more data than the user expected | A cap per direction, a limit per month checked before a test, and the use printed when the contract is set |
| The token | The token file | The disk | It is shown or stored | Read from a file, never an option, replaced in every message and in the database |
| The test server | The network | Strangers to the server | Bandwidth taken by strangers | Token, certificate for any address beyond private networks, tests and time limited, origin check |
| The computer | The answers of a server or of M-Lab | The network | Memory, time or an address that is not a test server | Limited messages, limited time, only `wss` (or `ws` for private addresses), no proxy |
| The judgement | The report | The reader | A partial period shown as if it were the whole record | The report names the runs that lie outside it and what they showed |
| The judgement | The report | The reader | A result left out because it is inconvenient, or one that blames the line for the computer | Fixed rules that do not read the speed, the groups add up to the runs, every run is in the table |

Out of scope: a provider that detects and favours the test server, a user who edits the database, and a hostile operating system.

## Constraints

Linux and macOS read the link, processor and counters. Other systems measure but cannot read them, so every run is set aside as unknown, which the report says. The reference machine is an Apple M4 Max.

| Budget | Target | Measured by |
|---|---|---|
| Start of `--version`, median of 200 runs | under 50 ms | the loop in CONTRIBUTING.md |
| `run` when nothing is due, median of 200 runs | under 100 ms | the same loop |
| `report` of 360 runs | under 500 ms | the same loop |
