# Shared App Lab agent validation — 6 October 2026

## Follow-up review: remaining agent round trips

The latest original commit/push attempts are still the sessions listed below;
CLI history contains no newer matching user task. Reviewing the latest benchmark
(`1093a088-ef00-461c-90a1-c5a9a2d3c3d1`) exposed three separate preflight commands,
an intermediate history read, a redundant snapshot and three separate final
checks. Its runtime was healthy; model/tool round trips remained expensive.

This follow-up preserves the existing runtime changes and adjusts only the
shared skill, its generic native reference, and benchmark instrumentation:

- Lead with discovery, checked action batches and one combined verification.
- Reuse supplied context and combine necessary preflight reads with inventory.
- Use authoritative final evidence directly instead of refreshing a busy UI first.
- Make the sample use explicit input invocation and bounded readiness waits.
- Resolve contradictory reference advice: stable IDs/role names across control
  replacement; fresh refs for ambiguity.
- Shorten the skill and request a brief result/proof instead of a procedural recap.
- Save the evaluated skill and SHA-256; separate tool and response timing in results.

All new evaluations use fresh Gemini 3.8 Flash (High) conversations, separate
profiles/repositories and local bare origins. They run sequentially. Setup is
outside the measurement. The harness independently verifies a new commit with
the requested subject, a clean checkout and equality with the actual bare
origin's `refs/heads/main` (not merely the local tracking ref).

| Follow-up run | Seconds | Tool calls | Tool seconds | Response seconds | Verified |
| --- | ---: | ---: | ---: | ---: | --- |
| Fresh baseline, existing skill | 83.49 | 9 | 14.88 | 65.07 | Yes |
| Expanded guidance 1 | 93.94 | 5 | 14.57 | 78.73 | Yes |
| Expanded guidance 2 | 87.04 | 7 | 13.15 | 70.51 | Yes |
| Shortened skill 1 | 78.76 | 6 | 12.47 | 63.20 | Yes |
| Shortened skill 2 | 72.36 | 6 | 14.20 | 55.18 | Yes |

The expanded guidance reduced calls but did **not** improve elapsed time over
the fresh baseline. One repeat still read launch help unnecessarily. This led
to the shorter final skill. Raw evidence is retained under
`.qa/agy-e2e/review-before`, `review-after-1`, and `review-after-2`.
Timing sums need not equal elapsed time because startup/transport are separate.

The final two runs averaged **75.56 seconds**, 9.5% below the fresh baseline,
with **6 rather than 9 tool calls** (33% fewer). Neither transcript shows a
failed command, stopped flow or redundant standalone snapshot/help call.
The sample is small: reduced round trips are repeatable here, but end-to-end
timing remains dominated by variable agent response time. This does not prove
that every future run will be faster or friction-free.

Final conversations are `1de05d04-b378-43b0-b13a-1023752fbcb5` and
`b8d1ed31-69b0-496b-887f-760e5c28257a`; evidence is in
`.qa/agy-e2e/review-short-1` and `review-short-2`. Both evaluated skill hash
`d5a7525d0d3bb7d9184a936601d1acf39fbf9c1254dbbd87fd14ff16985257b1`.
Verified local/remote heads are respectively
`32e62aeede4ac6ffeb39f49e34bde03af796e578` and
`45a0fb331351ae1447b49972d222da84e1dd057a`.

The benchmark parser tests and App Lab unit tests passed. Live Windows tests
passed for readiness, Unicode, guarded flows, lifecycle/handoff and gestures.
The separately enabled GitHub Desktop fast-flow test passed in 1.16 seconds
for its guarded operation plus observation. These are local tests, not a claim
about real network/authentication delays or guaranteed future agent behavior.
This follow-up evaluates the GitHub Desktop scenario; it does not send Discord
messages or claim a fresh Discord result. No app-specific skill was added.
The skill validator and benchmark `go vet` passed. Apphost `go vet` reports
the existing `unsafe.Pointer` warning at `win32_windows.go:490`; that file was
not changed by this follow-up.

## Earlier runtime validation

The shipped workflow is app-agnostic. No per-app skill, reference or production
recipe was retained. Fresh agents discovered controls through the shared skill
in a native Windows fixture, Chrome and GitHub Desktop.

The final commit/push runs completed in **87.76 and 151.89 seconds**, against
the controlled baseline's **186.80 seconds**. Tool calls fell from **18** to
**11 and 13**. Both final runs had zero failed commands and independently passed
clean-tree/new-commit/remote-hash verification. The observed average elapsed
reduction is **36%**; model timing variation and unnecessary agent checks remain.

## Reviewed sessions

Original session `9d86b558-bdf5-43d7-b890-46ba1050552e` spans 243 seconds / 30
tool calls. Newer attempts `df76720c-5b09-42d8-a5ae-a5bba7848de3` and
`fec2a2a0-ae7d-4850-af22-ea0035cbf5ac` span 330 seconds / 43 calls and 377
seconds / 47 calls. These are transcript spans, not controlled measurements;
the newer attempts overlapped on the same repository and process family.

Friction included updater-stub launches, single-instance handoff, premature
observations, process/window enumeration, force-killing by app name, repeated
help/guide reads, stale refs, label guesses, cached tree dumps and repeated checks.

## Shared changes

- Isolated launch resolves stable Squirrel runtimes by numeric version, requiring
  the same executable and adjacent Chromium files. Incomplete candidates are
  skipped. Explicit version paths, compatibility mode and other layouts remain.
- `launch --overview --text` combines launch and readable discovery. Optional
  `--ready TARGET` waits for a known enabled control; a read failure retains the
  launched app ID instead of prompting a duplicate launch.
- An owned private launcher that exits without a window fails promptly with
  handoff guidance. Private close allows up to two seconds for WM_CLOSE before
  job cleanup, preserving newly written profiles in the tested application.
- `flow --text` preserves results, errors and timings while printing readable
  controls. Structured JSON remains available. `snapshot --text` is accepted
  consistently. CLI `list` omits cached trees; `list --full` retains them. The
  GUI/HTTP inventory remains available.
- Successful flow observations and ordinary launch discovery poll read-only
  state locally. A semantic revision ignores UIA handle churn. Polling requires
  300 ms of stable controls, waits at least one second and stops after two
  seconds between provider reads. Known launch guards skip this settling pass;
  failed flows and screenshot requests keep immediate observation behavior.
- The shared skill emphasizes direct-shell calls, compact discovery, stable
  selectors, checked batches, evidence-based guards and one final verification.
  Stable controls do not prove that a background task has completed.

No application-specific state machine was added. Provider-family launch flags
concern accessibility/rendering. Custom canvases still require usable native
controls or the application's own scripting/API bridge.

## Fresh agents using only the shared skill

All commit/push runs used Gemini 3.8 Flash (High), a new conversation, a private
owner/profile, one changed text file on `main`, and a local bare origin. Setup
and independent post-run verification are outside the measured agent duration;
agent startup, reasoning, tool rounds and final response are included.

| Generic run | Seconds | Tool / terminal calls | Failed commands | Finding |
| --- | ---: | ---: | ---: | --- |
| Baseline | 186.80 | 18 / 16 | 1 | Original runtime/skill |
| 1 | 141.37 | 16 / 15 | 0 | Per-app notes removed |
| 2 | 132.67 | 13 / 12 | 0 | Independent repetition |
| 3 | 149.72 | 19 / 18 | 0 | Readable output; redundant reads remained |
| 4 | 180.59 | 12 / 11 | 0 | Busy frame triggered another observation |
| 5 | 110.16 | 9 / 8 | 0 | Local observation settling |
| 6 | 106.94 | 11 / 10 | 0 | Cached inventory dump exposed |
| 7 | 102.95 | 11 / 10 | 0 | Compact inventory and consistent text flags |
| 8 | 152.14 | 15 / 14 | 0 | Longer busy frame; variable reasoning |
| 9 | 87.76 | 11 / 10 | 0 | Final shared runtime and skill |
| 10 | 151.89 | 13 / 12 | 0 | Independent final repetition |

Final conversations: `ff7db397-9d8d-451b-8ecb-2be5ab872f3d` and
`1093a088-ef00-461c-90a1-c5a9a2d3c3d1`. Independent checks verified requested
subjects, clean working trees, and new local HEADs matching actual remote
`refs/heads/main`: `f89300d5a24462705bc62915d89c422d87eef772` and
`11db1bd324622e34c11b5140e9add7dbd9f94f1c`. Full-transcript audits found no
nonzero terminal exits in either final run.

Four additional fresh agents completed native Windows delayed-button/Unicode
tasks and Chrome local-form/Unicode tasks using the same skill. The final run
took **100.86 seconds**, **8 tool / 7 terminal calls**, with zero failed commands
(conversation `a0d75453-2896-4899-bab0-a2bdc2d6d2f2`). Actual returned UI text
verified `Applied 1: native proof Ω` and `Received: browser proof Ω`. An earlier
run exposed unsupported `snapshot --text`; the flag was fixed, then two fresh
cross-app runs passed without command failures.

Earlier app-guided experiments achieved 60–71 seconds using a special reference.
That reference was removed at the user's instruction; those timings are not
claimed for the shipped generic workflow. The baseline also made a bare-repo
HEAD lookup error (`master` versus actual `main`). Local origins exclude GitHub
authentication/network/signing delays. Native Chromium fill still costs about
two seconds. These results cannot guarantee friction-free future app/agent runs.

## Reproduce the original scenario

From the Feather repository root in PowerShell:

```powershell
& scripts/build-native.ps1
go build -o .qa/app-lab-agent.exe ./scripts/app-lab-agent
& .qa/app-lab-agent.exe -out .qa/agent-check-NEW-NAME `
  -github "$env:LOCALAPPDATA/GitHubDesktop/GitHubDesktop.exe"
```

The app-specific setup is a test fixture outside the timed agent task; it supplies
no app instructions or production recipe. Use a new output directory each time.
The harness refuses reuse and never resets/deletes a checkout. It creates a local
origin, repository, scoped Git config and private profile, proves the profile
survives reopening, then launches `agy --print` without continuation. It saves
the prompt, JSONL transcript, stderr and independently verified `result.json`.
No real remote or logged-in profile is used. Model, skill, native companion and
deadline are configurable. Auto-approval applies to the disposable test prompt.

Raw evidence is under ignored `.qa/agy-e2e`, including transcript-derived
`audit.json` files. All failures and superseded measurements were retained.

## Regression validation

App Lab unit/live Windows suites and the skill validator passed. Coverage includes
startup guards and retained IDs, prompt exit detection, close processing before
teardown, delayed readiness, semantic stability despite changing refs, readable
proof/error output, compact inventory, stopped-flow guards, window handoff and
viewport gestures. The Feather binary and native companion were rebuilt.

An earlier gesture run detected global-pointer movement; later focused/live
runs passed. Parallel Go suites intermittently exhausted the existing terminal
render test's virtual-time budget. Its focused and serialized package runs
passed; the tests were not weakened or skipped.
