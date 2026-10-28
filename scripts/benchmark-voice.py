"""Reproducible synthetic accent/name benchmark; never opens a microphone.

QA-only dependencies: moonshine-voice==0.1.5, edge-tts, soundfile.
Run inside a disposable venv. Audio and models are cached under .qa/voice-redesign.
"""
import argparse
import asyncio
import hashlib
import io
import json
import re
import statistics
import subprocess
import time
import zipfile
from pathlib import Path

import edge_tts
import soundfile as sf
import requests
from moonshine_voice import ModelArch, Transcriber
from moonshine_voice.download import get_model_for_language, _stt_dependency_manifest

ROOT = Path(__file__).resolve().parents[1] / ".qa" / "voice-redesign"
VOICES = ["en-US-AriaNeural", "en-US-GuyNeural", "en-GB-SoniaNeural", "en-GB-RyanNeural",
          "en-AU-WilliamNeural", "en-IN-NeerjaNeural", "en-ZA-LukeNeural", "en-IE-EmilyNeural"]
PHRASES = [
    "Open a new session called Peanut and start Codex.",
    "Ask Claude to review the authentication middleware.",
    "Rename this session Siobhan and launch Claude.",
    "Tell Codex to check PostgreSQL, Kubernetes, and the Qdrant integration.",
    "Create a session named Xylophora and ask Claude about quaternions.",
    "Dictate Mateo, Nguyen, Siobhan, Anushka, Zofia, and Xylophora.",
]
KEYTERMS = "Feather,Codex,Claude,OpenCode,Gemini,aider,Peanut"
MODELS = {"moonshine-tiny": ModelArch.TINY_STREAMING, "moonshine-small": ModelArch.SMALL_STREAMING,
          "moonshine-medium": ModelArch.MEDIUM_STREAMING}


def tokens(text):
    return re.findall(r"[a-z0-9]+", text.lower())


def distance(a, b):
    row = list(range(len(b) + 1))
    for i, x in enumerate(a, 1):
        next_row = [i]
        for j, y in enumerate(b, 1):
            next_row.append(min(next_row[-1] + 1, row[j] + 1, row[j - 1] + (x != y)))
        row = next_row
    return row[-1]


async def fixtures():
    audio_dir = ROOT / "audio"
    audio_dir.mkdir(parents=True, exist_ok=True)
    limit = asyncio.Semaphore(3)

    async def make(voice, n, text):
        wav = audio_dir / f"{voice}-{n}.wav"
        if not wav.exists():
            async with limit:
                mp3 = wav.with_suffix(".mp3")
                for attempt in range(3):
                    try:
                        await edge_tts.Communicate(text, voice).save(str(mp3))
                        subprocess.run(["ffmpeg", "-hide_banner", "-loglevel", "error", "-y", "-i", str(mp3),
                                        "-ar", "16000", "-ac", "1", str(wav)], check=True)
                        break
                    except Exception:
                        if attempt == 2:
                            raise
                        await asyncio.sleep(2)
        return {"voice": voice, "phrase": n, "expected": text, "file": str(wav)}

    return await asyncio.gather(*(make(voice, n, text) for voice in VOICES for n, text in enumerate(PHRASES)))


def benchmark(model_names, clips):
    rows, assets = [], {}
    for name in model_names:
        arch = MODELS[name]
        print(f"Preparing {name}", flush=True)
        path, _ = get_model_for_language("en", arch, cache_root=ROOT / "models")
        manifest = _stt_dependency_manifest("en", arch)
        assets[name] = {"path": path, "arch": int(arch), "manifest": manifest}
        for hinted in [False, True]:
            start = time.perf_counter()
            transcriber = Transcriber(path, arch, options={"keyterms": KEYTERMS} if hinted else {})
            loaded = time.perf_counter() - start
            for clip in clips:
                audio, rate = sf.read(clip["file"], dtype="float32")
                start = time.perf_counter()
                result = transcriber.transcribe_without_streaming(audio.tolist(), rate)
                elapsed = time.perf_counter() - start
                heard = " ".join(line.text for line in result.lines).strip()
                expected = tokens(clip["expected"])
                row = {**clip, "model": name, "hinted": hinted, "heard": heard, "seconds": elapsed,
                       "audioSeconds": len(audio) / rate, "errors": distance(expected, tokens(heard)),
                       "words": len(expected), "loadSeconds": loaded}
                rows.append(row)
                (ROOT / "benchmark-results.json").write_text(json.dumps({"rows": rows, "assets": assets}, indent=2), encoding="utf-8")
            transcriber.close()
            subset = [r for r in rows if r["model"] == name and r["hinted"] == hinted]
            print(json.dumps({"model": name, "hinted": hinted, "clips": len(subset),
                              "wer": sum(r["errors"] for r in subset) / sum(r["words"] for r in subset),
                              "medianSeconds": statistics.median(r["seconds"] for r in subset)}), flush=True)


def whisper_benchmark(clips):
    folder = ROOT / "whisper"
    folder.mkdir(exist_ok=True)
    executable = next(iter(folder.rglob("whisper-cli.exe")), None)
    if not executable:
        response = requests.get("https://github.com/ggml-org/whisper.cpp/releases/download/b5454/whisper-bin-x64.zip", timeout=90)
        response.raise_for_status()
        if hashlib.sha256(response.content).hexdigest() != "6ba69e3482d7826214f90a6a9c84ca07782aec1e1d0c6a7c30c994fd5d816ccb":
            raise ValueError("Whisper runtime checksum mismatch")
        with zipfile.ZipFile(io.BytesIO(response.content)) as archive:
            archive.extractall(folder)
        executable = next(folder.rglob("whisper-cli.exe"))
    model = folder / "ggml-base.en-q5_1.bin"
    digest = "4baf70dd0d7c4247ba2b81fafd9c01005ac77c2f9ef064e00dcf195d0e2fdd2f"
    if not model.exists() or hashlib.sha256(model.read_bytes()).hexdigest() != digest:
        response = requests.get("https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-base.en-q5_1.bin", timeout=120)
        response.raise_for_status()
        if hashlib.sha256(response.content).hexdigest() != digest:
            raise ValueError("Whisper model checksum mismatch")
        model.write_bytes(response.content)
    rows = []
    for hinted in [False, True]:
        for clip in clips:
            output = folder / "transcript"
            args = [str(executable), "-m", str(model), "-f", clip["file"], "-t", "6", "-otxt", "-of", str(output), "-nt", "-l", "en"]
            if hinted:
                args += ["--prompt", KEYTERMS]
            started = time.perf_counter()
            subprocess.run(args, capture_output=True, check=True)
            elapsed = time.perf_counter() - started
            heard = output.with_suffix(".txt").read_text(encoding="utf-8-sig").strip()
            expected = tokens(clip["expected"])
            rows.append({**clip, "model": "whisper-base.en-q5_1", "hinted": hinted, "heard": heard,
                         "seconds": elapsed, "errors": distance(expected, tokens(heard)), "words": len(expected)})
            (ROOT / "whisper-results.json").write_text(json.dumps({"rows": rows, "bytes": model.stat().st_size}, indent=2), encoding="utf-8")
        subset = [r for r in rows if r["hinted"] == hinted]
        print(json.dumps({"model": "whisper-base.en-q5_1", "hinted": hinted,
                          "wer": sum(r["errors"] for r in subset) / sum(r["words"] for r in subset),
                          "medianSeconds": statistics.median(r["seconds"] for r in subset)}), flush=True)


def report():
    data = json.loads((ROOT / "benchmark-results.json").read_text(encoding="utf-8"))
    baseline = json.loads((ROOT / "whisper-results.json").read_text(encoding="utf-8"))
    rows = data["rows"] + baseline["rows"]
    lines = ["# Local voice model benchmark", "", "Run on 2026-10-28 on an AMD Ryzen 5 2600 (six cores, twelve threads), using CPU recognition.", "",
             "48 synthetic clips cover eight neural voices: US Aria and Guy, British Sonia and Ryan, Australian William, Indian Neerja, South African Luke, and Irish Emily. Six phrases include Codex, Claude, Peanut, PostgreSQL, Kubernetes, Qdrant, quaternions, Mateo, Nguyen, Siobhan, Anushka, Zofia and the invented name Xylophora.", "",
             "Each model ran every clip without hints and with the same small hint list: Feather, Codex, Claude, OpenCode, Gemini, aider, Peanut. Unfamiliar names and technical terms were not leaked into that list. Audio was synthesized with Microsoft Edge neural voices; recognition ran locally. No microphone recording was used.", "",
             "| Model | Model download | WER without hints | WER with hints | Median clip time with hints |", "|---|---:|---:|---:|---:|"]
    for name in [*MODELS, "whisper-base.en-q5_1"]:
        groups = [[r for r in rows if r["model"] == name and r["hinted"] == hint] for hint in [False, True]]
        if not all(groups):
            continue
        size = baseline["bytes"] if name.startswith("whisper") else sum(f["size"] for group in data["assets"][name]["manifest"]["groups"] for f in group["files"])
        error = [sum(r["errors"] for r in group) / sum(r["words"] for r in group) * 100 for group in groups]
        lines.append(f"| {name} | {size / 1e6:.1f} MB | {error[0]:.1f}% | {error[1]:.1f}% | {statistics.median(r['seconds'] for r in groups[1]):.2f} s |")
    lines += ["", "## Choice and limits", "", "Feather defaults to Moonshine Small Streaming. Tiny saves disk and CPU but makes substantially more errors on this corpus. Medium improves accuracy at a larger download and higher CPU cost. The compact Whisper baseline was less accurate than Moonshine Small with the supplied context and slower in this test.", "",
              "This is a focused synthetic stress test, not a general speech leaderboard or a guarantee for every accent. Rare names dominate the errors. TTS accents do not substitute for testing spontaneous speech, different microphones, room noise or a particular user's voice. Moonshine timings use a loaded model; Whisper timings include CLI startup and model load per clip. These clip timings are not streaming first-word latency.", "",
              "Agent/session/terminal names are supplied as runtime hints in the app. Users can add names in Settings → Voice controller → Names & vocabulary. The editable transcript remains available. The controller resolves plausible agent-name errors against actual workspace targets; dictation stays literal.", "",
              "Examples of remaining Small-model misses with hints:", "", "| Voice | Expected | Heard |", "|---|---|---|"]
    misses = [r for r in rows if r["model"] == "moonshine-small" and r["hinted"] and r["errors"]]
    for row in misses[:6]:
        lines.append(f"| {row['voice']} | {row['expected']} | {row['heard']} |")
    lines += ["", "## Reproduce", "", "Create a disposable Python environment and install `moonshine-voice==0.1.5`, `edge-tts` and `soundfile`; FFmpeg is used only to prepare benchmark fixtures. The Feather app itself needs neither Python nor FFmpeg.", "", "```powershell", ".qa/voice-redesign/bench-env/Scripts/python.exe scripts/benchmark-voice.py --models moonshine-tiny moonshine-small moonshine-medium --whisper", ".qa/voice-redesign/bench-env/Scripts/python.exe scripts/benchmark-voice.py --report", "```", "", "Raw transcripts, per-clip latency, fixtures and manifests are cached in `.qa/voice-redesign/benchmark-results.json`, `whisper-results.json` and `fixtures.json`. There are 384 scored passes across four models and two hint conditions.", "",
              "The production Windows worker was separately exercised with the Aria fixture: automatic runtime/model setup, partial transcripts, final transcript, and later starts from its cache. The authenticated Codex integration separately produced validated plans for terminal selection and a multi-step request creating Peanut, launching Codex and prompting it about Qdrant.", "",
              "Sources: [Moonshine models](https://github.com/moonshine-ai/moonshine/blob/main/docs/models/available-models.md), [runtime vocabulary hints](https://github.com/moonshine-ai/moonshine/blob/main/docs/models/domain-customization.md), [Whisper model files](https://github.com/ggml-org/whisper.cpp/blob/master/models/README.md).", ""]
    (ROOT.parents[1] / "docs" / "voice-benchmark.md").write_text("\n".join(lines), encoding="utf-8")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--models", nargs="+", choices=MODELS, default=["moonshine-tiny", "moonshine-small"])
    parser.add_argument("--whisper", action="store_true")
    parser.add_argument("--report", action="store_true")
    args = parser.parse_args()
    ROOT.mkdir(parents=True, exist_ok=True)
    if args.report:
        report()
        raise SystemExit(0)
    clips = asyncio.run(fixtures())
    (ROOT / "fixtures.json").write_text(json.dumps(clips, indent=2), encoding="utf-8")
    print(f"Prepared {len(clips)} clips across {len(VOICES)} voices", flush=True)
    benchmark(args.models, clips)
    if args.whisper:
        whisper_benchmark(clips)
