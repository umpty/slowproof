<img src=".github/logo.svg" width="72" height="72" alt="">

# slowproof

Measures an internet connection for weeks and writes a report that says what was measured, what could have disturbed it and what it cannot show.

Not released yet.

## Install and update

Linux and macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/umpty/install/main/install.sh | sh -s -- slowproof
```

Windows:

```powershell
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/umpty/install/main/install.ps1))) -Name slowproof
```

Run the same command again to update. With Homebrew: `brew install umpty/tap/slowproof` and `brew upgrade`.

Until the first release, `make build` puts a binary for each system in `dist/`.

## Usage

Connect the computer to the router with a cable, tell the program what the provider promised and where to test, and let a timer call it.

```sh
slowproof contract --down 1000/800/600 --up 100/80/50
```

```
Download  1000 / 800 / 600 Mbit/s (maximum / normal / minimum)
Upload    100 / 80 / 50 Mbit/s
Counted as payload at 94 %: 940 / 752 / 564 down, 94 / 75.2 / 47 up
Tests: 4 a day, 6 seconds each way, 1 connection(s)
Data: about 663.8 MB a test at the normal speed, at most 1.1 GB. About 79.7 GB a month, at most 132.4 GB.
Limit: 50.0 GB a month, which lasts about 18 days at that rate: tests stop for the rest of the month. Change it with slowproof limits
```

The three speeds are the maximum, the normal and the minimum speed of the contract in Mbit/s. The data it will use is printed first. Change it before it starts:

```sh
slowproof limits --per-day 2 --month 30GB
```

Choose the server. A server of your own is a copy of this program on another computer (`slowproof serve`). M-Lab is the alternative, and it publishes every test together with the public address of this computer, so the program asks first:

```sh
slowproof server --url wss://test.example.org --token-file ~/.slowproof-token
slowproof server --mlab
```

Nothing is sent to M-Lab, and its servers are not asked, until `--mlab` was answered with yes. In a script, `--yes` answers.

Let the system call it every quarter of an hour. Each call finds out whether a planned test is due, which costs next to nothing. `slowproof timer` prints the file and installs nothing:

```sh
slowproof timer systemd > ~/.config/systemd/user/slowproof.service
slowproof timer systemd --timer > ~/.config/systemd/user/slowproof.timer
systemctl --user enable --now slowproof.timer
```

On macOS, `slowproof timer launchd > ~/Library/LaunchAgents/org.umpty.slowproof.plist` and `launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/org.umpty.slowproof.plist`. For cron, `slowproof timer cron` prints one line.

After some weeks:

```sh
slowproof report --from 2027-01-01 -o report.html --csv all.csv
```

```
Measured 334 times on 90 days, 25 failed, 36 set aside, 23 planned times not measured.
3 runs outside the plan are listed in the data but not counted.
Download  At least 800 Mbit/s in 228 of 273 (84 %, 95 % range 79 to 87 %). Lowest 367.5, median 860.6 Mbit/s.
          Below 600 Mbit/s on 24 of 90 days.
          24 of 24 results below it fall between 20:00 and 21:00.
Upload    At least 80 Mbit/s in 0 of 273 (0 %, 95 % range 0 to 1 %). Lowest 67.7, median 71.8 Mbit/s.
          Below 50 Mbit/s on 0 of 90 days.
```

That output is from invented data. `--lang nl` and `--lang de` write the page in Dutch and German. `slowproof status` shows the contract, the data used this month, the runs and the next planned test. `slowproof help` and `slowproof <command> --help` describe every option and exit code.

### What the report says

Every run is in exactly one group, and the groups add up to the number of runs:

| Group | Meaning |
|---|---|
| Counted | Measured over a cable of known speed that can show the normal speed, with the processor under 50 % before and 70 % during the test, and other traffic under 5 % of the normal speed before and after it. Only these results are held against the provider |
| Set aside | Wi-Fi, a VPN, another link, a link that cannot show the normal speed, a busy processor, other traffic, or something that could not be read. Shown, with the reason, and never held against the provider, because the result could be the cause |
| Failed | The test did not finish. The report says whether the cable was quiet, not why it failed |
| Not measured | The computer was off or asleep, the data limit of the month was reached, or the server refused |
| Outside the plan | Started with `run --now`. Kept, never counted: a test made when it feels slow is not a sample |

The rules do not look at the speed. The table of every run (`--csv`) holds all of them with their group and reasons. The first page says that it is not a certified measurement and not legal advice.

The report holds no public address, Wi-Fi name, computer name, user name, place or account, and lists what it holds. `--include-server` adds the host name of the test server.

### What it measures

A test is the ndt7 protocol of M-Lab, over one TCP connection, for a few seconds in each direction. Speeds are those of the payload, in 1,000,000 bit. A promised speed is counted as 94 % of it, because the headers take the rest (`--share` changes that). A single connection can measure lower than the line gives, above some hundred Mbit/s with delay, so `slowproof limits --connections 4` uses several to a server of your own. M-Lab allows a program four tests a day, so that is the most for `--mlab`.

Moments are random over the whole day, at least 90 minutes apart, from a seed made when the database was made. A planned moment that the computer sleeps through is recorded as not measured, never as failed.

### Reading the computer

On Linux and macOS the program reads the kind of link (cable, Wi-Fi, VPN), the speed of the cable port, the load of the processor and the traffic of the interface. A part that cannot be read is unknown, and a run with an unknown part is set aside. On other systems every run is set aside as unknown. The load of the processor during the test is read on Linux only; on macOS the load before the test counts.

## Configuration

Everything is in one database file: `$XDG_DATA_HOME/slowproof/slowproof.db`, `~/Library/Application Support/slowproof/slowproof.db` on macOS or `%LOCALAPPDATA%\slowproof\slowproof.db`. `--db file` or `SLOWPROOF_DB` choose another. `SLOWPROOF_LOCATE_URL` replaces the address that is asked where M-Lab's servers are; it is for tests.

## Development

```sh
make check
```

See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE)
