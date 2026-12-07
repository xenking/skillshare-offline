# Skillshare Offline Downloader

A modern, robust downloader for Skillshare courses that supports the new Cloudflare Streams video platform (2025).

> [!NOTE]  
> This tool is for educational and archival purposes only. Please support the creators by purchasing a subscription.

## Features

- **Cloudflare Streams Support**: Handles the new video delivery system that broke legacy downloaders.
- **Parallel Downloads**: Downloads several videos and their pieces at once (adjustable; 2 videos × 4 pieces by default).
- **Quality Selection**: Cap the quality (e.g. `720p`) or default to the best available; list what a class offers with `--list-qualities`.
- **Project Resources**: Downloads included class resources (zip, pdf, etc.) and instructions.
- **Anti-Detection**: Built-in browser fingerprinting to bypass bot detection.
- **Clean Organization**: Videos named and numbered correctly (e.g., `01. Introduction.mp4`).
- **Resumable**: Skips files that are already downloaded, retries unfinished ones, and renames videos whose lesson number changed instead of downloading them again.

## Installation

### Instant Install (Go)

If you have Go installed, you can install the tool directly:

```bash
go install github.com/xenking/skillshare-offline@latest
```

This installs the binary as `skillshare-offline` (in `$(go env GOPATH)/bin`). The examples below call it `skillshare-dl`; substitute whichever name you have.

### Pre-built Binaries

Check the [Releases](https://github.com/xenking/skillshare-offline/releases) page for your operating system.

### Build from Source

**Requirements**:

- [Go](https://go.dev/dl/) 1.25+
- [ffmpeg](https://ffmpeg.org/download.html) (must be in your PATH)

```bash
git clone https://github.com/xenking/skillshare-offline.git
cd skillshare-offline
go build -o skillshare-dl .
```

Or with `make`:

| Command          | What it does                                                                        |
| ---------------- | ----------------------------------------------------------------------------------- |
| `make build`     | Builds `./skillshare-dl` for this machine                                           |
| `make check`     | Checks formatting, runs `go vet` and the tests (the video tests also need ffmpeg)   |
| `make build-all` | Builds release binaries into `dist/`, e.g. `dist/skillshare-dl-windows-amd64.exe` |

### GitHub Actions

- **CI** (`.github/workflows/ci.yml`) checks formatting and runs `go vet`, the tests and a build of every platform on each push and pull request.
- **Release** (`.github/workflows/release.yml`) runs the same checks, then builds binaries for Windows, Linux and macOS and publishes them whenever a tag like `v1.0.0` is pushed. Each binary reports that tag with `skillshare-dl version`.

## Usage

1. **Login to Skillshare** in your browser.
2. **Export your cookies** to a `cookies.txt` file (using a browser extension like "Get cookies.txt LOCALLY").
3. **Run the `download` command** (alias `dl`). The subcommand is required — flags go after it:

```bash
# Basic usage
./skillshare-dl download --url "class-url" --cookie-file cookies.txt

# Example
./skillshare-dl download \
  --url "https://www.skillshare.com/en/classes/3d-modeling-for-beginners/123456" \
  --cookie-file cookies.txt \
  --output-dir ./downloads

# Short flags, up to 720p, videos only
./skillshare-dl dl -c "class-url" -o ./downloads -q 720p --skip-resources

# See which qualities a class offers, without downloading
./skillshare-dl download --url "class-url" --list-qualities
```

Run `./skillshare-dl help` to list commands.

### Options

| Flag               | Short | Description                                                 | Default         |
| ------------------ | ----- | ----------------------------------------------------------- | --------------- |
| `--url`            | `-c`  | Full URL of the Skillshare class                            | (Required)      |
| `--cookie-file`    |       | Path to cookies file (Netscape `cookies.txt` or raw header) | `cookies.txt`   |
| `--output-dir`     | `-o`  | Directory to save downloads                                 | `./downloaded`  |
| `--quality`        | `-q`  | Highest quality to download: `720p`, `1080` or `1920x1080`  | Best available  |
| `--list-qualities` |       | List the qualities the class offers, then exit              | `false`         |
| `--skip-videos`    |       | Skip video downloads (resources only)                       | `false`         |
| `--skip-resources` |       | Skip class resources/attachments                            | `false`         |
| `--parallel-videos`   |  | Videos downloaded at once (1–8)                          | `2`             |
| `--parallel-segments` |  | Pieces of each video downloaded at once (1–16)           | `4`             |
| `--verbose`        | `-v`  | Enable debug logging                                        | `false`         |

`--quality` is a ceiling: you get that quality if the class has it, otherwise the next lower one. If every stream is higher, the smallest one is used.

Lessons are numbered in class order (by the lesson rank Skillshare provides). Titles are turned into file names that work on Windows, macOS and Linux.

### Output layout

```
downloads/
└── [123456] Class Title/
    ├── 01. Introduction.mp4
    ├── 02. ....mp4
    └── resources/
        ├── Project_Instructions.html
        └── attachment.zip
```

## Troubleshooting

- **403 Forbidden / Authentication Failed**: Your `cookies.txt` might be expired or invalid. Refresh the skillshare page and export fresh cookies.
- **`unknown command` / `no such command "--url"`**: You left out the `download` subcommand. Use `skillshare-dl download --url ...`.
- **ffmpeg not found**: Ensure `ffmpeg` is installed and available in your system terminal.
- **TLS Handshake Error**: If you see networking errors, ensure you are not blocking Cloudflare domains. The tool uses a Firefox fingerprint to blend in.

## License

MIT License. See [LICENSE](LICENSE) for details.

## Disclaimer

This software is provided "as is" without warranty of any kind. The authors are not responsible for any misuse.
