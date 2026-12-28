<img src=".github/logo.svg" width="72" height="72" alt="">

# slowproof

Measures an internet connection for weeks and writes a report that says what was measured and what could have disturbed it.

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

## Usage

```sh
slowproof
```

## Development

```sh
make check
```

See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE)
