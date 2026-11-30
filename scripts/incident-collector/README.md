# Incident collector (starter)

This directory contains read-only, one-shot host collection scripts for an incident investigation:

- `collect_windows.ps1` collects Windows host state and selected Windows Event Log records.
- `collect_windows.bat` is a small launcher for the PowerShell collector.
- `collect_linux.sh` collects Linux host state, recent journal/authentication logs, and persistence metadata.
- `collector_agent.go` builds one Windows/Linux executable with two modes: `offline` saves evidence locally, and `service` lets the tracing agent start the fixed scripts remotely over HTTP on a private network.

Both modes save the original archive, SHA-256 checksum, and a standalone `analysis_bundle.md` on the endpoint. Offline mode does not upload data. Service mode returns the analysis bundle to Yak while retaining the original evidence package in its configured output directory. Collection is read-only: it does not change system configuration, terminate processes, or execute collected files. Review evidence before sharing it because event logs and process command lines can contain usernames, IP addresses, file paths, and other sensitive information.

## Run the compiled collector offline

The executable defaults to offline mode and collects the previous 24 hours. Its default output directory is `incident-collections` beside the executable. Run it from PowerShell or Command Prompt to see the printed paths:

```powershell
.\scripts\incident-collector\incident-collector-agent.exe -since-hours 24
```

`-since-hours` accepts 1–168. Use `-output-dir C:\case\evidence` to choose another destination. The executable prints the evidence directory, archive, verified archive SHA-256, and AI analysis bundle. Upload the printed `*.analysis_bundle.md` file to the tracing agent; keep the ZIP/TAR.GZ archive as the original evidence.

## On-demand collection from the tracing agent

Service mode is the optional remote path. Start it on the affected endpoint, then give the tracing agent its HTTP IP/port. The agent can check connectivity, start a bounded collection, poll status, and fetch the generated bundle into the Yak server's temporary directory. The endpoint retains the original archive and checksum under `<output-dir>/job-<job-id>/`; job status includes the archive path and SHA-256. Endpoint evidence is not automatically deleted.

The API is deliberately narrow: health check, start one read-only collection, query job status, and fetch the resulting Markdown bundle. It accepts no shell command, arbitrary path, scan target, or vulnerability-scan operation. The service uses plain HTTP, a fresh random 256-bit bearer token, and an allowlist containing exact private/loopback/link-local caller IPs (`/32` for IPv4 or `/128` for IPv6). The default listen address is loopback only; choose the endpoint's private IP explicitly and allow only the Yak server's source IP. Configure network firewall rules the same way. The Yak server must be able to route to that private IP.

HTTP does not encrypt traffic: the bearer token and evidence bundle travel in plaintext. Use this mode only on a trusted isolated network or VPN, and do not expose the port to the public Internet.

Build from the repository root (the source uses only the Go standard library):

```powershell
go build -o .\scripts\incident-collector\incident-collector-agent.exe .\scripts\incident-collector\collector_agent.go
```

To cross-compile a Linux amd64 agent from PowerShell:

```powershell
$env:GOOS = 'linux'
$env:GOARCH = 'amd64'
go build -o .\scripts\incident-collector\incident-collector-agent-linux-amd64 .\scripts\incident-collector\collector_agent.go
Remove-Item Env:GOOS
Remove-Item Env:GOARCH
```

Start the endpoint agent from PowerShell (replace the sample IPs):

```powershell
.\scripts\incident-collector\incident-collector-agent.exe -mode service -listen 192.168.1.20:8765 -allow-cidr 192.168.1.10/32
```

After the listener starts, it prints a fresh 64-character token to the console. Copy the token and the `http://<endpoint-private-ip>:8765` address into the `事件调查溯源智能体` conversation. The tool passes that token in its authenticated requests; no Yak-side token environment variable is needed. Restarting the endpoint generates a different token and clears its in-memory job list, so use the newly printed token and restart the collection if needed. On Linux, use the same arguments with the Linux executable.

The token is a bearer credential: anyone who obtains it and can reach the endpoint from an allowed IP can access the collection API. Pasting it into the AI conversation places it in that conversation and tool-call record. Use a trusted network, restrict access to the conversation, and do not share the token elsewhere.

After receiving the endpoint and token, the agent checks the endpoint, describes the collection scope, asks for confirmation, then starts and retrieves the bundle after approval. The returned bundle is saved on the Yak server and read by the agent; the temporary copy is removed after analysis.

The endpoint must be reachable from the Yak backend. If routing/NAT/firewall rules prevent inbound access, this direct IP/port mode will not work; an outbound authenticated channel or managed relay is a separate follow-up design.

## Use with the incident tracing agent

In offline mode, upload the standalone `*.analysis_bundle.md` file printed by the executable to the AI Senso `事件调查溯源智能体` conversation, then describe the incident window and investigation question. Keep the ZIP/TAR.GZ archive as the original evidence package. The bundle includes text/CSV/JSON evidence up to 20 MiB of source data and marks any omitted files; upload omitted originals separately when needed. Upload only evidence you are authorized to share.

## Windows

Run from PowerShell:

```powershell
Set-ExecutionPolicy -Scope Process Bypass
.\collect_windows.ps1 -Since '2026-11-20 00:00:00' -OutputDirectory 'C:\case\evidence'
```

Or from Command Prompt:

```bat
collect_windows.bat -Since "2026-11-20 00:00:00" -OutputDirectory "C:\case\evidence"
```

The default time window is the previous seven days. Running as Administrator can make the Security log and some process details readable; the script does not elevate itself. Each configured event channel is capped at 5,000 records by default; change `-MaxEventsPerLog` when needed.

## Linux

```bash
chmod +x ./collect_linux.sh
sudo ./collect_linux.sh --since "7 days ago" --out /tmp/incident-evidence
```

The output is a timestamped `.tar.gz` archive plus a `.sha256` sidecar. `--since` is passed to `journalctl`; the default is `7 days ago`.

## Initial scope and limits

This is a starter collector, not a complete forensic acquisition suite. It collects current process/network/service state and bounded operating-system logs. Historical process execution, downloads, and infection chains can only be reconstructed when the endpoint already retained suitable evidence (for example, relevant Windows audit/Sysmon events or Linux audit/journal records). It does not collect memory, full disk images, browser history, or suspicious file contents. The analysis bundle is a convenience copy of collected text evidence, not a normalized event schema and not a substitute for original files or sample analysis.

Some channels or commands may be unavailable or require elevated privileges. The scripts record collection errors and continue with the remaining sources; an incomplete archive must not be treated as proof that an event did not occur.
