# Local voice model benchmark

Run on 2026-10-28 on an AMD Ryzen 5 2600 (six cores, twelve threads), using CPU recognition.

48 synthetic clips cover eight neural voices: US Aria and Guy, British Sonia and Ryan, Australian William, Indian Neerja, South African Luke, and Irish Emily. Six phrases include Codex, Claude, Peanut, PostgreSQL, Kubernetes, Qdrant, quaternions, Mateo, Nguyen, Siobhan, Anushka, Zofia and the invented name Xylophora.

Each model ran every clip without hints and with the same small hint list: Feather, Codex, Claude, OpenCode, Gemini, aider, Peanut. Unfamiliar names and technical terms were not leaked into that list. Audio was synthesized with Microsoft Edge neural voices; recognition ran locally. No microphone recording was used.

| Model | Model download | WER without hints | WER with hints | Median clip time with hints |
|---|---:|---:|---:|---:|
| moonshine-tiny | 45.2 MB | 32.6% | 28.9% | 0.52 s |
| moonshine-small | 142.3 MB | 22.3% | 17.9% | 0.87 s |
| moonshine-medium | 269.1 MB | 18.1% | 14.5% | 1.75 s |
| whisper-base.en-q5_1 | 59.7 MB | 21.6% | 23.3% | 2.36 s |

## Choice and limits

Feather defaults to Moonshine Small Streaming. Tiny saves disk and CPU but makes substantially more errors on this corpus. Medium improves accuracy at a larger download and higher CPU cost. The compact Whisper baseline was less accurate than Moonshine Small with the supplied context and slower in this test.

This is a focused synthetic stress test, not a general speech leaderboard or a guarantee for every accent. Rare names dominate the errors. TTS accents do not substitute for testing spontaneous speech, different microphones, room noise or a particular user's voice. Moonshine timings use a loaded model; Whisper timings include CLI startup and model load per clip. These clip timings are not streaming first-word latency.

Agent/session/terminal names are supplied as runtime hints in the app. Users can add names in Settings → Voice controller → Names & vocabulary. The editable transcript remains available. The controller resolves plausible agent-name errors against actual workspace targets; dictation stays literal.

Examples of remaining Small-model misses with hints:

| Voice | Expected | Heard |
|---|---|---|
| en-US-AriaNeural | Rename this session Siobhan and launch Claude. | Rename this session "Chavant" and "Launch Claude". |
| en-US-AriaNeural | Tell Codex to check PostgreSQL, Kubernetes, and the Qdrant integration. | Tail codex to check post-greSQL, kubernetes, and the grant integration. |
| en-US-AriaNeural | Create a session named Xylophora and ask Claude about quaternions. | create a session named xylophra and ask Claude about quaternions |
| en-US-AriaNeural | Dictate Mateo, Nguyen, Siobhan, Anushka, Zofia, and Xylophora. | Dictate Matteo, in Gwyn, Chivan, Anushka, Zofia, and Xylophora. |
| en-US-GuyNeural | Rename this session Siobhan and launch Claude. | Rename this session "Shivan and Launch Claude". |
| en-US-GuyNeural | Tell Codex to check PostgreSQL, Kubernetes, and the Qdrant integration. | Tell Codex to check PostgreSQL, Kubernetes, and the current integration. |

## Reproduce

Create a disposable Python environment and install `moonshine-voice==0.1.5`, `edge-tts` and `soundfile`; FFmpeg is used only to prepare benchmark fixtures. The Feather app itself needs neither Python nor FFmpeg.

```powershell
.qa/voice-redesign/bench-env/Scripts/python.exe scripts/benchmark-voice.py --models moonshine-tiny moonshine-small moonshine-medium --whisper
.qa/voice-redesign/bench-env/Scripts/python.exe scripts/benchmark-voice.py --report
```

Raw transcripts, per-clip latency, fixtures and manifests are cached in `.qa/voice-redesign/benchmark-results.json`, `whisper-results.json` and `fixtures.json`. There are 384 scored passes across four models and two hint conditions.

The production Windows worker was separately exercised with the Aria fixture: automatic runtime/model setup, partial transcripts, final transcript, and later starts from its cache. The authenticated Codex integration separately produced validated plans for terminal selection and a multi-step request creating Peanut, launching Codex and prompting it about Qdrant.

OpenCode 2.1.0 passed the installed catalog and isolated voice-agent loading checks on the same date, listing ten explicitly named free models. The live plan smoke test reached the provider but returned “Free usage limit reached.” OpenCode command accuracy remains unverified until the provider accepts a request; no paid fallback was used.

Sources: [Moonshine models](https://github.com/moonshine-ai/moonshine/blob/main/docs/models/available-models.md), [runtime vocabulary hints](https://github.com/moonshine-ai/moonshine/blob/main/docs/models/domain-customization.md), [Whisper model files](https://github.com/ggml-org/whisper.cpp/blob/master/models/README.md).
