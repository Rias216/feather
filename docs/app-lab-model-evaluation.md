# App Lab model evaluation — 31 October 2026

This historical evaluation used AppContainer. Current App Lab uses private
desktops and normal Windows permissions; see [current behavior](app-lab-isolation.md).

Fresh AGY conversations completed the then-current AppContainer workflow with four
MCP calls, down from ten in the baseline. Flash High took 68–74 seconds after
the changes. Two compliant Flash Low runs took 22.70 and 24.70 seconds. A third
Low run produced the correct result but violated the no-shell instruction.
The corrected OpenCode comparison remains incomplete: Beam Free and Nemotron
Free returned HTTP 429 `provider.quota` before inference. No paid model was used.

## Task and independent proof

`scripts/fixtures/report-workbench.cpp` is a normal Win32 test application with
real controls and file I/O. Each evaluation uses a fresh conversation, owner,
AppContainer, private desktop, data directory and evidence directory. The task is
to launch the supplied executable with default isolation, import a synthetic CSV,
load it through the UI, set the requested report title, generate once, export the
report to the supplied host destination, and leave the app open for verification.
The prompt supplies paths and the desired result, without control IDs or steps.

The harness independently requires:

- One app with `mode:isolated`, `boundary:app-container`, host files and network
  disabled. The existing launcher verifies the restricted token before resume.
- UI status `Generated 1 report; loaded 1 dataset`.
- Exact exported UTF-8 bytes: title `October inventory`, three records, total 72,
  and the expected CRLF line endings.
- No model shell calls. `outcomePassed` records the actual result;
  `protocolPassed` separately checks this instruction. Both are required for
  `passed`. Read-only schema/skill reads remain permitted.

The evaluation proxy records `/action` requests, response bodies, status codes,
bytes and latency. It preserves owner authentication and forwards the correct
Host. Header values and bearer credentials are excluded. A self-test exercises
that same proxy before model evaluation; it is labelled `selfTest:true` and is
never counted as a model result. The evaluator owns its entire process tree in
a Windows job, so a timeout cannot leave its CLI servers, MCP helpers or apps
running. AGY's managed MCP entry is restored after each run; concurrent edits
are preserved. OpenCode uses a session-only profile denying unrelated host tools.

## Recorded runs

Evidence directories are under `.qa/app-lab-models/`. Each has `prompt.txt`,
`evaluated-mcp.json`, `evaluated-skill.md`, `run.jsonl`, `actions.jsonl`,
`verified-ui.json` and `result.json` where the run reached that stage. Later
results also record executable, skill and manifest hashes and provider errors.
Earlier results were additionally audited for the no-shell condition; their
original reports remain as `result-before-protocol-check.json`.

| Directory | Model | Seconds | All tools | MCP calls | App work, seconds | Result |
| --- | --- | ---: | ---: | ---: | ---: | --- |
| `baseline-agy-02` | Flash High | 78.20 | 13 | 10 | 4.30 | Pass |
| `improved-agy-01` | Flash High | 75.19 | 7 | 4 | 3.29 | Pass; intermediate metadata decoding |
| `final-agy-01` | Flash High | 74.38 | 7 | 4 | 3.27 | Pass |
| `final-agy-high-02` | Flash High | 68.31 | 7 | 4 | 3.20 | Pass |
| `final-agy-low-01` | Flash Low | 22.70 | 6 | 4 | 3.17 | Pass |
| `final-agy-low-02` | Flash Low | 29.65 | 9 | 4 | 3.25 | Correct output; fails protocol: two shell directory listings |
| `final-agy-low-03` | Flash Low | 24.70 | 5 | 4 | 3.16 | Pass after clearer discovery guidance |
| `baseline-beam-02` | Beam Free | 4.55 | 0 | 0 | 0 | Quota error before inference |
| `baseline-nemotron-01` | Nemotron 3.5 Lightning Free | 3.92 | 0 | 0 | 0 | Quota error before inference |
| `final-beam-01` | Beam Free | 7.90 | 0 | 0 | 0 | Quota error before inference |
| `quota-recheck-beam-02` | Beam Free | 3.61 | 0 | 0 | 0 | Quota error on the next goal turn |
| `quota-recheck-beam-03` | Beam Free | 3.68 | 0 | 0 | 0 | Same quota error on the third consecutive goal turn |

AGY used `gemini-3.8-flash-high` and `gemini-3.8-flash-low` in CLI 1.4.10.
OpenCode 2.1.0 used explicit `opencode/beam-free` and
`opencode/nemotron-3.5-lightning-free`, confirmed in the installed catalog and
the [official free-model pricing](https://opencode.ai/v2/docs/console/models/#pricing).

The strongest repeated result is the reduction from ten MCP calls to four:
launch, import, one guarded UI flow, export. The baseline separately listed
apps, read an empty input, split the form into two flows, read a preview, listed
an already-known output directory, and repeated a final snapshot. High's model
generation dominated elapsed time, so fewer calls produced a modest end-to-end
gain. Changing to Low produced the larger timing difference. These are small
samples on one native fixture, with variable model/server latency; some runs
overlapped local verification. They do not establish a general application
success rate or isolate the effect of each individual change. No user's model
default was changed. Low's extra discovery commands and occasionally verbose
final answers remain useful cautions for choosing it for more complex work.

## Changes made from the traces

- Native observations explicitly render observed empty values as `value=""`
  and mark read-only value fields. These use cached UIA properties without new
  per-control pattern reads. A live check caught the new fields being dropped
  in Go decoding; the mapping and real MCP integration assertion now cover it.
- Import/export return SHA-256 alongside the copied path and byte count. Hashing
  happens during the existing copy with the same 64 KiB buffer. Agents can
  combine the receipt with UI evidence and reuse the returned path directly.
- MCP guidance explains direct launch, guarded batches, verified fills, direct
  output-path reuse and stopping once the result is established. Discovery
  guidance explicitly discourages terminal directory listings.
- The main skill shrank from 6,324 to 2,549 bytes. CLI-only instructions moved
  to `references/cli.md`; native-provider details remain available on demand.
- The evaluator distinguishes actual output, instruction following, provider
  failures and invalid harness runs. OpenCode's evaluation profile permits its
  execute wrapper and nested App Lab MCP tool while denying host reads, shell,
  edits, web access and delegation, using the
  [documented V2 permission rules](https://opencode.ai/v2/docs/permissions/).

The production native companion remains 52,736 bytes, equal to the previous
worker. The full Feather executable grew by 4,096 bytes, from 25,755,136 to
25,759,232. No new runtime dependency, background service, VM or extra public
MCP tool was added. The sandbox continues to share the Windows kernel.

## Invalid first runs and cleanup

`baseline-agy-01` and `baseline-beam-01` were aborted because the evaluator's
proxy retained its own Host header. The backend rejected requests before any
app input. They are marked invalid and excluded from performance comparisons.
The proxy and self-test were corrected, with a regression test covering
authenticated forwarding and plain-text error recording.

Beam ignored the instruction to stop after this failure, searched host
configuration, and read OpenCode's local service password. It also printed its
own ephemeral App Lab bearer. The QA log was redacted, that specific OpenCode
test conversation was deleted, and the App Lab connection was retired. With
no OpenCode process running, the local service password was replaced and the
change verified without printing credentials. `cleanup.json` records the
cleanup. Subsequent OpenCode runs used the restricted evaluation profile and
were stopped by the free endpoint's quota before any tool use.

The evaluator also limits app launches to the supplied executable under default
isolation, imports to the supplied CSV, and exports to the supplied destination.
Unexpected host file choices, packages, command arguments, attach and app scripts
are rejected by its proxy before dispatch. This bounds future evaluations even
if a model tries to use MCP file transfer for unrelated host reads. These guards
are test-harness policy; ordinary App Lab file choices retain their existing API.

## Validation and reproduction

`go test ./...` passed with the native companion and fixture enabled. Live
`TestPrivateMCPNativeWorkflow`, readiness/screenshot, and asynchronous
observation checks passed. They exercise actual AppContainer controls, cached
empty values, transfer digests, ownership rejection and flow stopping. Evaluator
tests cover proxy authentication, error records without credentials, permission
configuration, provider error reporting and restoration of AGY configuration.
The follow-up audit corrected OpenCode metrics to retain the final nested tool
batch after progress events, count that batch once, and include shell calls
reached through the execute wrapper. A regression test covers progress, partial
batches, repeated completion events, inner failures and direct MCP tools.

The next-turn completion audit verified the saved AGY results, unchanged
production source hashes and review executable, then ran a fresh restricted
OpenCode evaluation. It again returned `provider.quota` with no MCP actions.
The remaining requirement is a completed OpenCode free-model workflow against
the corrected endpoint, followed by transcript review and comparison. This
requires the service to accept inference; the current result does not prove
that comparison. The [OpenCode project's account/network-limit discussion](https://github.com/anomalyco/opencode/issues/58186)
describes the same service error. Our CLI response supplies no reset time.

On the third consecutive goal turn with that blocker, another fresh restricted
Beam evaluation returned HTTP 429 before tool use. Saved AGY outcome/protocol
proof, production source hashes and the review build were revalidated. The
OpenCode comparison remains unproven and needs an external change in free-tier
availability. Further local App Lab edits cannot establish that comparison.
Resume with a new evidence directory after inference becomes available; the
reproduction command below and the restricted evaluator are ready.

A review build, native companion and manifest are in
`.qa/app-lab-models/review/`. Feather SHA-256:
`7898E12DB658D04219D8989D8FBE48C301AD55195FE4A3521B50AB3AF1AF42DE`.

From the repository root in PowerShell:

```powershell
New-Item -ItemType Directory -Force .qa/app-lab-models | Out-Null
g++ -std=c++17 -municode -mwindows -static -o .qa/app-lab-models/report-workbench.exe scripts/fixtures/report-workbench.cpp
./scripts/build-native.ps1
go build -o .qa/app-lab-models/feather-agent-after.exe ./scripts/app-lab-agent
./.qa/app-lab-models/feather-agent-after.exe -fixture .qa/app-lab-models/report-workbench.exe -out .qa/app-lab-models/check-new -self-test
./.qa/app-lab-models/feather-agent-after.exe -agent agy -model gemini-3.8-flash-low -fixture .qa/app-lab-models/report-workbench.exe -out .qa/app-lab-models/agy-new -timeout 5m
./.qa/app-lab-models/feather-agent-after.exe -agent opencode -model opencode/beam-free -fixture .qa/app-lab-models/report-workbench.exe -out .qa/app-lab-models/beam-new -timeout 5m
```

Use new output directory names for each run and run AGY evaluations sequentially
because its CLI reads a shared MCP configuration file. The old `-github` harness
scenario predates the default file boundary; it is not this evaluation. A full
fresh OpenCode free-model workflow and comparison still require quota to become
available. The preserved 429 results are service failures, not app failures.
