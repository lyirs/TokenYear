# TokenYear

Make an annual token report from your coding apps and an optional New API relay. TokenYear ranks models by token count, gives each family a color, and exports a PNG or a complete CSV.

[**Download TokenYear.exe for Windows x64**](https://github.com/lyirs/TokenYear/releases/latest/download/TokenYear.exe) · [Release notes and SHA-256](https://github.com/lyirs/TokenYear/releases/latest)

## Start on Windows

**Download and double-click `TokenYear.exe`.** The app opens in your default browser. You do not need an installer, a terminal, Python, or a package manager.

The executable is unsigned. If Windows displays a warning, you can [check the download](#verify-the-download) before opening it.

1. Choose the year. TokenYear preselects apps with local logs. Uncheck any you want to leave out.
2. If you use a **New API relay**, select it and enter its URL and access key. Skip this step for local logs only.
3. Click **Generate report**. You can cancel a scan or view the successful results if a source fails.
4. Click **Export PNG** to save the picture. **Export all models as CSV** saves the full ranking, including any models below the ellipsis.

![TokenYear source picker with local apps and optional relay fields](docs/sources.png)

## Which relay key should I use?

| Key | Coverage |
| --- | --- |
| Read-only dashboard token, normally `nap_…` | The account history your New API site retains for the selected year. This is the recommended option. |
| Standard `sk-…` API key | Recent requests for that key only. The site limits the log length, so this may cover only part of the year. |
| No key | Choose **Import files instead** and select a personal usage CSV from your relay dashboard. |

Use the HTTPS root of a trusted New API site or its `/v1` address. For a service running on this computer, an HTTP loopback address also works. Usage endpoints vary by provider. A generic OpenAI-compatible inference address may not expose New API history.

**Count each request once.** If Codex sent its requests through your relay, both logs can include those tokens. Choose one source for that traffic. When only part of an app's traffic used the relay, import a filtered export or reconcile the overlap first.

## Customize your report

![TokenYear showing four local apps, a relay and a report with fictional usage](docs/screenshot.png)

- Open a source name to check its dates, totals, and skipped records. **Choose sources** runs a new scan and replaces the previous scan. Files and manual entries remain available.
- Under **Models shown**, select a top count, the entire ranking, or **End at model** to choose the last visible row. The annual total always includes every selected model.
- Adjust model colors and grouping. The live preview matches the exported PNG.
- Save your results before closing or refreshing. A fresh session starts with an empty report.

## What stays on your computer

The executable opens a private loopback connection to its own editor. It checks for log files before you start and reads only the selected apps when you click **Generate report**. It passes daily model totals to the editor, leaving out prompts and responses.

Relay queries are optional. The local collector sends the key only to the address you enter and refuses redirects. TokenYear does not write the key to disk. The local process exits after you close the page or the session times out.

## Local coverage

| App | Default location | Counting method |
| --- | --- | --- |
| Codex | `~/.codex/sessions`, `~/.codex/archived_sessions` | Uses response IDs and compares usage counters to reduce duplicates in older sessions. |
| Claude Code | `~/.claude/projects` | Keeps the most complete record per message, including cache reads and writes. |
| Antigravity | `~/.gemini/antigravity/brain` | Reads `transcript_full.jsonl` usage records. |
| DeepSeek Harness | `~/.dsh/sessions` | Reads message and stream totals, preferring response IDs. |
| Gemini CLI | `~/.gemini/tmp/*/chats` | Appears when log files are detected. Reads `session-*.json`. |

The Windows app reads compressed logs directly. It respects `CODEX_HOME` and `CLAUDE_CONFIG_DIR`. Local scans use UTC. Deleted sessions, cloud-only activity, and logs on other devices can leave gaps. Older Codex logs without stable identifiers may contain duplicates. A local total can therefore differ from an account dashboard.

## File imports and other platforms

Open `index.html` in the extracted project folder for an entirely offline editor. Keep the `assets` folder next to it. The HTML edition accepts files and pasted rows. Use the executable for automatic log discovery or direct relay access.

The simplest input is a UTF-8 file with two columns. Try the [sample summary](examples/models.csv) or paste these rows into **Enter manually**.

```csv
model,tokens
gpt-5.4,1250000
gemini-3.1-pro-high,820000
gemini-3.1-pro-medium,180000
```

With **Merge reasoning levels** on, the two Gemini rows combine into 1,000,000 tokens. The report total stays at 2,250,000 tokens either way.

| Source | What to import |
| --- | --- |
| Model summary | `model,tokens` with nonnegative integers. Optional columns include `date`, `year`, and `request_id`. |
| [New API](examples/new-api.csv) | Personal usage CSV or a successful `/api/data/self` JSON response. For CSV logs, the editor counts consumption rows and adds input and output once. |
| OpenAI | Usage CSV grouped by model, or JSON with per-model results in time buckets. An account total alone cannot identify models. |
| ccusage | Daily JSON with `modelBreakdowns` or a `models` object. The editor reads each breakdown once and skips the outer totals. |
| TokenYear collector | A JSON summary grouped by app, UTC date, and model. Each app has its own checkbox. |

Dated rows use the calendar date in the file. Unix timestamps use UTC. Undated rows stay in the year selected during import. For large files, choose CSV or TSV. The editor reads them in chunks and limits JSON files to 128 MB.

## How totals work

- Model names are case-insensitive. Reasoning levels and dated releases can be merged independently. Mini, Max, and Flash remain distinct. Codex Auto Review shares the GPT color and keeps its own row.
- The editor skips identical files. Within a year, records with matching request IDs, original model names, and token counts contribute once.
- A client log, a relay, and a provider statement can describe the same call. When request IDs are missing, check for overlap before enabling an unchecked source. Summary totals alone cannot establish which calls overlap.
- **Automatic** uses K, M, B, and T for short totals. **Exact count** shows the full integer. The CSV always preserves exact counts.
- PNG exports are normally 2,160 pixels wide. Very long rankings may use a lower resolution or end with an ellipsis to stay within browser canvas limits.

## Verify the download

Open PowerShell in the folder containing the executable and run

```powershell
Get-FileHash .\TokenYear.exe -Algorithm SHA256
```

Compare the result with the SHA-256 in the [release notes](https://github.com/lyirs/TokenYear/releases) for your version. If the values differ, discard the file.

## Build from source

The source ZIP contains no executable. For the ready-to-run app, [download TokenYear.exe](https://github.com/lyirs/TokenYear/releases/latest/download/TokenYear.exe).

The Windows release uses Go 1.23 or newer. The binary embeds the editor, the collectors and the [third-party notices](THIRD_PARTY_NOTICES.txt). Its Windows icon and version resource are checked in. Run `go run ./tools/winicon` only when updating those resources.

From the project root in PowerShell on 64-bit Windows, run

```powershell
go test ./...
go vet ./...
go build -buildvcs=false -trimpath -ldflags="-H=windowsgui -s -w" -o dist/TokenYear.exe .
```

The browser code is plain HTML, CSS and JavaScript. Run `node --test tests/core.test.js` with Node 20+ to test the importer. The older Python utilities in `tools/` are optional for developers who maintain existing workflows. They are separate from the Windows executable.

The screenshots use sample data. Exclude all personal exports, logs, and credentials from public builds.
