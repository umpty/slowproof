<img src=".github/logo.svg" width="72" height="72" alt="">

# slowproof

Measures an internet connection for weeks and writes a report that says what was measured, what could have disturbed it and what it cannot show.

For the strongest proof: one computer on a cable, every other device in the home switched off, and nothing else running on the computer. The program cannot see other devices, and a provider will name them first.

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
Tests: 4 a day, 6 seconds each way, 1 connection(s)
Data: about 706.2 MB a test at the normal speed, at most 1.1 GB. About 84.7 GB a month, at most 132.4 GB.
Limit: 50.0 GB a month, which lasts about 17 days at that rate: tests stop for the rest of the month. Change it with slowproof limits
```

The three speeds are the maximum, the normal and the minimum speed of the contract in Mbit/s. They are compared with what was measured as they are. The data it will use is printed first. Change it before it starts:

```sh
slowproof limits --per-day 2 --month 30GB
```

Choose the server. A server of your own is a copy of this program on another computer, outside your home (`slowproof serve`). M-Lab is the alternative, and it publishes every test together with the public address of this computer, so the program asks first:

```sh
slowproof server --url wss://test.example.org --token-file ~/.slowproof-token
slowproof server --mlab
```

Nothing is sent to M-Lab, and its servers are not asked, until `--mlab` was answered with yes. In a script, `--yes` answers. A server on this computer is refused. A server in a private network is accepted, and every result is then set aside, because it would measure the home network. For a server reached by a name, the address the name leads to at that moment decides.

Let the system call it every quarter of an hour. Each call finds out whether a planned test is due, which costs next to nothing. `slowproof timer` prints the file and installs nothing. On Linux with systemd:

```sh
mkdir -p ~/.config/systemd/user
slowproof timer systemd > ~/.config/systemd/user/slowproof.service
slowproof timer systemd --timer > ~/.config/systemd/user/slowproof.timer
systemctl --user enable --now slowproof.timer
loginctl enable-linger "$USER"
```

The timer of a user stops when the user logs out, unless linger is on. A planned test that was missed is recorded as "slowproof was not running". When the program is a link that survives updates, `--program /path/to/link` writes that path and not the place the link points to.

Look with `slowproof status` after a day. A test counts only when this computer does next to nothing else on the line: before and after a test at most 5 % of the normal speed (at least 0.1 Mbit/s) in each direction, and during it 10 % beyond the test itself. On a slow line a program that syncs, backs up, updates or streams is enough to lose nearly every test. When most of the latest tests are lost that way, `status` and `run` say so, with what this line allows. A timer runs `run --quiet`, which says nothing.

On macOS:

```sh
mkdir -p ~/Library/LaunchAgents
slowproof timer launchd > ~/Library/LaunchAgents/org.umpty.slowproof.plist
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/org.umpty.slowproof.plist
```

For cron, `slowproof timer cron` prints one line.

After some weeks:

```sh
slowproof report --from 2027-01-01 -o report.html --csv all.csv
```

```
Measured 334 times on 90 days: 25 failed, 36 not counted (12 of them because of other traffic), 23 planned times not measured.
3 runs outside the plan are in the table but not counted.
Download  At least 800 Mbit/s in 228 of 273 results (84 %, 95 % interval 79 to 87 %). Lowest value 391, median 915.5 Mbit/s.
          Below 600 Mbit/s on 24 of 90 days.
          24 of the 24 results below it fall between 20:00 and 21:00.
Upload    At least 80 Mbit/s in 201 of 273 results (74 %, 95 % interval 68 to 78 %). Lowest value 77.6, median 82 Mbit/s.
          Below 50 Mbit/s on 0 of 90 days.
```

That output is from invented data. `--lang nl` and `--lang de` write the page in Dutch and German, with the numbers and dates of that language. A report over a part of the record always says how many runs lie outside it, from when to when, and what they showed. `slowproof status` shows the contract, the data used this month, the runs and the next planned test. `slowproof help` and `slowproof <command> --help` describe every option and exit code.

### What the report says

Every run is in exactly one group, and the groups add up to the number of runs:

| Group | Meaning |
|---|---|
| Counted | Measured over a cable of known speed that can show the normal speed, to a server that is not in the home, with the processor under 50 % before and 70 % during the test, and no other traffic seen on this computer. Only these results are held against the provider |
| Other traffic on this computer | The computer itself counted more traffic than the test carried: before or after the test, or during it beyond what the system counted for the connections of the test itself (resent packets included) plus 5 %. Where the system does not give that count, the allowance is 40 % of the payload, and the report says how much other traffic can then stay unseen. Shown with the reason, and not held against the provider |
| Not counted | Wi-Fi, a route through a VPN or another virtual link, another link, a port that cannot show the normal speed, a server in the home, a busy processor, or something that could not be read. The result could be the cause |
| Failed | The test did not finish because of the connection. The report says whether the cable was quiet, not why it failed |
| Not measured | slowproof was not running (the computer off, asleep or the user logged out), the computer slept during the test, the program was stopped, the data limit of the month, or the server refused, could not be reached or did not answer as a test server (a certificate that is not right is that too) |
| Asked for, outside the plan | Started with `run --now`. Kept, never counted: a test made when it feels slow is not a sample |

The rules do not look at the speed. The table of every run (`--csv`) holds all of them with their group and reasons, and both the moment a test was planned for and the moment it began. The first page says that it is not a certified measurement and not legal advice, and how to get the strongest proof.

What cannot be seen is said too: other devices in the home. A television or a second computer on the same line is the first thing a provider will name. The ACM of the Netherlands asks for the same: a cable, and every other device off.

The report holds no public address, Wi-Fi name, computer name, user name, place or account, and lists what it holds. `--include-server` adds the host name of the test server.

### What it measures

A test is the ndt7 protocol of M-Lab, for a few seconds in each direction, one connection unless you choose more for a server of your own. Speeds are those of the payload, in 1,000,000 bit. A promised speed is taken as the payload speed too, as the guidance of BEREC asks of contracts and of measurements (BoR (22) 81). A port cannot show the whole of its own speed: an Ethernet port shows at most 94 % as payload, so a run whose port cannot show the normal speed is set aside, and a promised speed that the port can never show is marked "cannot be shown with this port" and not counted as missed. A single connection can measure less than the line gives, above some hundred Mbit/s with delay; `slowproof limits --connections 4` uses several. Several connections together are one speed: all the bytes over the whole time. M-Lab allows a program four tests a day, so that is the most for `--mlab`.

The test goes over the interface that the system uses to reach the test server, not the one of the default route: a VPN that leaves the default route alone is still seen.

Moments are random over the whole day, at least 90 minutes apart (less on a day of 23 hours with 16 tests), from a seed made when the database was made. A planned moment that was missed is recorded as not measured, never as failed.

### Reading the computer

On Linux and macOS the program reads the kind of link (cable, Wi-Fi, VPN), the speed of the cable port, the load of the processor (averaged over all processors) and the traffic of the interface. A part that cannot be read is unknown, and a run with an unknown part is not counted. On other systems every run is set aside as unknown. The load of the processor during the test is read on Linux only; on macOS the load before the test counts, and the report says so.

## Configuration

Everything is in one database file: `$XDG_DATA_HOME/slowproof/slowproof.db`, `~/Library/Application Support/slowproof/slowproof.db` on macOS or `%LOCALAPPDATA%\slowproof\slowproof.db`. `--db file` or `SLOWPROOF_DB` choose another. `SLOWPROOF_LOCATE_URL` replaces the address that is asked where M-Lab's servers are; it is for tests.

## Remove everything

Stop the timer, remove its files, the database and the program:

```sh
systemctl --user disable --now slowproof.timer
rm ~/.config/systemd/user/slowproof.service ~/.config/systemd/user/slowproof.timer
rm -r ~/.local/share/slowproof
```

On macOS:

```sh
launchctl bootout gui/$(id -u) ~/Library/LaunchAgents/org.umpty.slowproof.plist
rm ~/Library/LaunchAgents/org.umpty.slowproof.plist
rm -r ~/Library/Application\ Support/slowproof
```

With cron, remove the line with `crontab -e`. The database holds every measurement and the contract: the report and the table are the copy to keep. If you chose a token file, remove it too. Then remove the program as you installed it (`brew uninstall slowproof`, or delete the file).

## Development

```sh
make check
```

See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE)
