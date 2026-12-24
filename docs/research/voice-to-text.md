# Voice to text without sending audio away

Research for [#9](https://github.com/papito/deerdairy/issues/9). It feeds [#18](https://github.com/papito/deerdairy/issues/18) (how voice to text works) and [#26](https://github.com/papito/deerdairy/issues/26) (packaging, signing and releases).

Sources were read on 2026-12-24, when the stable browsers were Chrome 159, Edge 152, Firefox 162 and Safari 27.3. Source code links are pinned to a commit. No model was downloaded or run; every speed and accuracy figure is someone else's. **Unverified** marks anything not confirmed in a primary source. **Inference** marks a conclusion of ours.

## Short answer

Audio can stay on the computer, in every browser, if Deer Dairy runs its own speech model. The browser's and the operating system's own tools keep it local only in some cases.

| Option | Does audio leave the computer? | Works in | What we ship | Main problem |
| --- | --- | --- | --- | --- |
| Model run by the Go program | Never | Every browser | A 2–23 MB library per platform, plus a 335 MB model downloaded on request | Third-party compiled C++ to ship, sign and update |
| Model run inside the page | Never | Every current browser, in theory | About 7 MB of code, plus a 142–269 MB model | No published browser speeds; least proven |
| Browser speech recognition | Chrome and Edge: yes, unless told not to. Safari: sometimes. Firefox: never. | Chrome and Firefox on desktop | Nothing | Safari gives no guarantee, and quality varies by browser |
| Dictation built into the OS | macOS: usually not. Windows voice typing: always. Linux: nothing built in. | Any text field | Nothing | Out of our control, and sends audio to Microsoft on Windows |

## Recommendations

For #18:

1. **State in the spec that recognition always runs on the user's computer.** It is achievable, so there is no need for an online fallback.
2. **Record in the page, transcribe when the user stops, insert the text, discard the audio.** The best model for our needs, Cohere Nano, works only on finished recordings. A one-minute recording should take 3–4 seconds on a 2020 laptop (**inference** from the [figures below](#models)).
3. **Start with [transcribe.cpp](https://github.com/handy-computer/transcribe.cpp) and the Cohere Transcribe 2 Nano model.** Both allow use in a GPL-3 app, the model punctuates, and it covers 14 languages.
4. **Prototype before committing.** The library dates from April 2026 and the model from December 2026. Keep them behind one small interface, "audio samples in, text out", so either can be replaced. Whisper Small runs in the same library and is the conservative fallback.
5. **Download the model only when the user turns the feature on**, after showing its size and where it comes from.
6. **Do not rely on the browser's speech recognition.** If it is ever offered, set `processLocally = true` and never use Safari's version.
7. **Leave OS dictation working** by using normal text fields, and warn Windows users that Windows + H sends audio to Microsoft.

For #26:

1. **Deer Dairy itself can still be built without C.** Go can load a ready-made library at run time. The download is then no longer pure Go.
2. **Run the library in a separate helper process**, so a crash in it cannot take down the server or lose unsaved text.
3. **On macOS, sign the library with our own Team ID**, or macOS may refuse to load it.
4. **Pin the model's address, size and SHA-256 in the source code.** Refuse a file that does not match.

One conflict needs a decision: browsers remember microphone permission [per port](#microphone-access), but the [local server research](https://github.com/papito/deerdairy/blob/research/local-server-protection/docs/research/local-server-protection.md) recommends a random port. With a random port, the user is asked for the microphone again after every launch.

If #26 rejects shipping compiled C++, the next best choice is Moonshine [inside the page](#models-run-inside-the-page).

## Models run by the Go program

### Engines

| Engine, latest release | Code license | From Go | Ready-made builds | Notes |
| --- | --- | --- | --- | --- |
| [transcribe.cpp 0.6.0](https://github.com/handy-computer/transcribe.cpp/tree/fcdf11ce393741db1bf7a84c9d3b6d74c6684866) | MIT | No Go package. Has a [C interface](https://github.com/handy-computer/transcribe.cpp/blob/fcdf11ce393741db1bf7a84c9d3b6d74c6684866/include/transcribe.h) meant to be loaded at run time. | [macOS, Linux, Windows](https://github.com/handy-computer/transcribe.cpp/releases/tag/v0.6.0), 2–23 MB compressed. No Windows on Arm. | Runs 16 model families, including all those below except Vosk. Its interface changed in [0.2](https://github.com/handy-computer/transcribe.cpp/blob/fcdf11ce393741db1bf7a84c9d3b6d74c6684866/docs/migrating-to-0.2.md) and [0.4](https://github.com/handy-computer/transcribe.cpp/blob/fcdf11ce393741db1bf7a84c9d3b6d74c6684866/docs/migrating-to-0.4.md). |
| [whisper.cpp 1.9.6](https://github.com/ggml-org/whisper.cpp/tree/c331e9ca30b539cb5104150cabd654b6d6cd011c) | MIT | Official package, [needs C](https://github.com/ggml-org/whisper.cpp/blob/c331e9ca30b539cb5104150cabd654b6d6cd011c/bindings/go/whisper.go) | [Windows and Linux programs](https://github.com/ggml-org/whisper.cpp/releases/tag/b5907); macOS gets only a developer framework | The best established. Also runs [Parakeet](https://github.com/ggml-org/whisper.cpp/blob/c331e9ca30b539cb5104150cabd654b6d6cd011c/include/parakeet.h) since June 2026. |
| [parakeet.cpp 0.6.1](https://github.com/mudler/parakeet.cpp/tree/01abde80dd018570f7590bf59fcb46a495e8c0c2) | MIT | LocalAI [loads it from Go without C](https://github.com/mudler/LocalAI/blob/67c5d12b1340d336c5cbe587e2506f2050414e06/backend/go/parakeet-cpp/main.go) | [All three](https://github.com/mudler/parakeet.cpp/releases/tag/v0.6.1), 1–3 MB for CPU | Parakeet-type models only. Firefox uses it too. |
| [sherpa-onnx 2.0.4](https://github.com/k2-fsa/sherpa-onnx/tree/9992167630b02e43effa8f925330d575740372f9) | Apache-2.0 | Official package, [needs C](https://github.com/k2-fsa/sherpa-onnx/blob/9992167630b02e43effa8f925330d575740372f9/scripts/go/sherpa_onnx.go#L46) | [All three](https://github.com/k2-fsa/sherpa-onnx/releases/tag/v2.0.4), 10–14 MB | Mature, with many models |
| [Vosk 0.3.50](https://github.com/alphacep/vosk-api/tree/62eff59f481bed86f32c16f0b5748902fee6a8f6) | Apache-2.0 | Official package, [needs C](https://github.com/alphacep/vosk-api/blob/62eff59f481bed86f32c16f0b5748902fee6a8f6/go/vosk.go) | [Windows and Linux](https://github.com/alphacep/vosk-api/releases/tag/v0.3.45), from the older 0.3.45 | Light, but far less accurate |

[purego](https://github.com/ebitengine/purego/tree/3285936baefd47c19d8189973c7cb0349c6a77e4) lets Go call a C library without a C compiler. It supports 64-bit macOS, Windows and Linux, and calls itself beta. On Linux it [links to the system's `libdl.so.2`](https://github.com/ebitengine/purego/blob/3285936baefd47c19d8189973c7cb0349c6a77e4/dlfcn_nocgo_linux.go), so the program is no longer fully static and should not be expected to run on systems without glibc, such as Alpine (**inference**).

The helper process can be Deer Dairy starting a second copy of itself (**inference**). Only that copy loads the library. It receives audio and returns text over pipes, and never sees the Passphrase or the Journal's keys.

Two other routes were considered:

- **Pure Go.** [wazero](https://github.com/wazero/wazero) runs WebAssembly inside Go without C. No maintained speech project built on it turned up, and it cannot use the GPU. **Unverified:** whether it would be fast enough.
- **Apple's own speech models.** [SpeechAnalyzer](https://developer.apple.com/documentation/speech/speechanalyzer) (macOS 26 and later) uses models that [macOS downloads and shares between apps](https://developer.apple.com/documentation/speech/assetinventory). It would need a Swift helper and does nothing for Windows or Linux.

### Models

"Error" is the share of words wrong in English. LibriSpeech is clean audiobook reading, so treat it as a best case. FLEURS is harder. "Speed" is how many seconds of audio are processed per second, on the CPU of an AMD Ryzen 7 PRO 4750U, a 2020 laptop chip, using a 35-second clip.

| Model | License | Languages | Shows words as you speak | Download | Error: LibriSpeech / FLEURS | Speed |
| --- | --- | --- | --- | --- | --- | --- |
| [Cohere Transcribe 2 Nano][m-cohere] | Apache-2.0 | 14 | No | 335 MB | 1.6% / 4.1% | 18× |
| [Nemotron Labs Unified 0.6B][m-unified] | OpenMDW-1.1 | 25, European | Yes | 485 MB | 1.7% / 4.7% | 14× |
| [Parakeet Unified EN 0.6B][m-pk-en] | NVIDIA Open Model License | English | Yes | 477 MB | 1.6% / 4.0% | 12× |
| [Parakeet TDT 0.6B v3][m-pk-v3] | CC-BY-4.0 | 25, European | No | 485 MB | 2.0% / 4.8% | 12× |
| [Parakeet TDT-CTC 110M][m-pk-110] | CC-BY-4.0 | English | No | 90 MB | 2.5% / 6.1% | 41× |
| [Moonshine Streaming Medium][m-moon] | MIT | English | Yes | 296 MB | 2.2% / 7.9% | 6× |
| [Whisper Small][m-w-small] | Apache-2.0 | 99 | No | 172 MB | 3.4% / 6.5% | 7× |
| [Whisper Large v3 Turbo][m-w-turbo] | MIT | 100 | No | 536 MB | 2.0% / 4.4% | 1.8× |

All rows come from the [transcribe.cpp catalog](https://github.com/handy-computer/transcribe.cpp/tree/fcdf11ce393741db1bf7a84c9d3b6d74c6684866/catalog), measured by that project with one set of tools. Download, LibriSpeech and speed are for the smallest published file. FLEURS is published only for the larger 8-bit file.

- **Language counts are not quality promises.** Whisper Small's error is [21% in Malay and over 100% in Malayalam](https://github.com/handy-computer/transcribe.cpp/blob/fcdf11ce393741db1bf7a84c9d3b6d74c6684866/docs/models/whisper-small.md).
- **Punctuation matters for a Journal.** Cohere's model [always punctuates and capitalizes](https://github.com/handy-computer/transcribe.cpp/blob/fcdf11ce393741db1bf7a84c9d3b6d74c6684866/docs/models/cohere-v2.md#capabilities), and the two "Unified" models do too. **Unverified:** whether Moonshine does.
- **One to watch.** IBM's [Granite Speech 5.0 TurboCTC](https://huggingface.co/ibm-granite/granite-speech-5.0-470m-turboctc/blob/b8e0718e5b6d70b2e079add8a07c7689c95b89f1/README.md) (Apache-2.0) gained punctuation and seven languages in October 2026. The [transcribe.cpp version](https://github.com/handy-computer/transcribe.cpp/blob/fcdf11ce393741db1bf7a84c9d3b6d74c6684866/docs/models/granite-speech-5.0-470m-turboctc.md) is still the earlier, English-only release.
- **Memory.** Cohere Nano peaks at [0.5–0.8 GB on the CPU](https://github.com/handy-computer/transcribe.cpp/blob/fcdf11ce393741db1bf7a84c9d3b6d74c6684866/docs/models/cohere-v2.md#memory). Stop the helper when it is idle.
- **Vosk** publishes [its own figures](https://alphacephei.com/vosk/models): 9.9% LibriSpeech error for the 40 MB English model and 5.7% for the 1.8 GB one. Punctuation needs a separate 1.6 GB model.

### Live words or a finished recording

Transcribing a finished recording is simpler, and more models can do it. Showing words live needs a model built for it, a constant stream of audio, and text on screen that keeps changing.

Whisper is not built for live use. whisper.cpp calls its own live example [naive](https://github.com/ggml-org/whisper.cpp/blob/c331e9ca30b539cb5104150cabd654b6d6cd011c/examples/stream/README.md). If live words turn out to matter, Nemotron Labs Unified runs in the same library, with a delay of [0.16 to 2 seconds](https://github.com/handy-computer/transcribe.cpp/blob/fcdf11ce393741db1bf7a84c9d3b6d74c6684866/docs/models/nemotron-labs-unified-asr-0.6b.md#streaming).

### Downloading and checking the model

- The Cohere file is on [Hugging Face](https://huggingface.co/handy-computer/cohere-transcribe-2.0-nano-gguf/tree/e964315c3683c5c767418452ccce0819f455ac11). An address containing the commit, not `main`, always returns the same file. Hugging Face publishes each file's SHA-256, but the value to trust is the one written in our source code.
- Download to a temporary name, check size and hash, then rename. Check again before loading, because a model file is input to C++ code.
- The download tells the host the user's IP address and that they wanted this model. It is the only network request the feature needs.
- GitHub Releases could host a copy, so users depend on one source instead of two. Files must be [under 2 GiB](https://docs.github.com/en/repositories/releasing-projects-on-github/about-releases).
- Including the model in the app would make every download about 335 MB larger, even for people who never dictate.

### Signing on macOS

With Apple's hardened runtime, a program can load only libraries [signed by Apple or by the same team](https://developer.apple.com/documentation/bundleresources/entitlements/com.apple.security.cs.disable-library-validation). The protection can be switched off, but Gatekeeper then checks the app more strictly. Signing the library ourselves avoids that. If Deer Dairy is one executable, the library has to be unpacked to disk before it can be loaded (**inference**).

## Models run inside the page

The page can run the model itself with WebAssembly, or on the GPU with WebGPU. The Go program only serves files, so this is the one route that keeps a single executable with no native code outside the browser.

- **Moonshine** has a [ready-made browser package](https://github.com/moonshine-ai/moonshine/blob/d8d8fa29d05ca67441a7719e70099f9f48917a93/language-bindings/wasm/README.md) (MIT, version 0.1.6). English models are [142 MB (Small) and 269 MB (Medium)](https://github.com/moonshine-ai/moonshine/blob/d8d8fa29d05ca67441a7719e70099f9f48917a93/core/moonshine-model-file-metadata.generated.cpp). It publishes [delays for native builds](https://github.com/moonshine-ai/moonshine/blob/d8d8fa29d05ca67441a7719e70099f9f48917a93/docs/moonshine-vs-whisper.md), 59 ms on a MacBook Pro for Medium, but none for browsers.
- **[Transformers.js](https://github.com/huggingface/transformers.js) 4.3.2** (Apache-2.0) runs Whisper, Moonshine and others. A browser version of [Cohere Nano](https://huggingface.co/onnx-community/cohere-transcribe-2.0-nano-ONNX/blob/772ddbc4c50b683b944afd58dc48e1bbc9040797/README.md) exists (373–544 MB), but its authors say it has not been tested in browsers.
- **whisper.cpp** has a browser demo. It claims [2–3 times real time](https://github.com/ggml-org/whisper.cpp/blob/c331e9ca30b539cb5104150cabd654b6d6cd011c/examples/whisper.wasm/README.md) for its two smallest models, on unnamed hardware, and calls that "not great".

Limits:

- **WebGPU is uneven.** Per [MDN's data](https://github.com/mdn/browser-compat-data/blob/45854e0a80a5b9b2cabc407dbc5d6fa06972b685/api/GPU.json), Firefox lacks it on Linux and Intel Macs, and Chrome on Linux needs a recent Intel GPU. WebAssembly is the common base.
- **Fast WebAssembly needs two extra headers**, `Cross-Origin-Opener-Policy: same-origin` and `Cross-Origin-Embedder-Policy: require-corp`. The page's security policy must also [allow `wasm-unsafe-eval`](https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Headers/Content-Security-Policy), which loosens it slightly.
- **These packages download models, and sometimes code, from the internet by default.** Point them at our own server. Browser storage is tied to the port, so the Go program should keep the model, not the browser.

## The browser's own speech recognition

The Web Speech API lets a page ask the browser for text. By default the browser may send the audio away. A newer setting, [`processLocally`](https://webaudio.github.io/web-speech-api/#dom-speechrecognition-processlocally), requires recognition on the device.

| Browser | Default | On-device mode | Limits |
| --- | --- | --- | --- |
| Chrome 139+, desktop | Sends audio [to Google][cr-server] | `processLocally = true`. If it cannot run locally it [fails][cr-fail] rather than [falling back][cr-fallback]. | [17 languages][cr-langs], [about 60 MB each](https://groups.google.com/a/chromium.org/g/blink-dev/c/VNOok2dbmHM). The default quality level is meant for [short commands](https://groups.google.com/a/chromium.org/g/blink-dev/c/P8P-x7AnC6I). The "dictation" level is [off by default][cr-dictation] in the source. |
| Edge | Sends audio [to Microsoft](https://learn.microsoft.com/en-us/legal/microsoft-edge/privacy) | Documented only for [test versions, behind a flag](https://learn.microsoft.com/en-us/microsoft-edge/web-ai/speech-recognition-api) | Six languages |
| Firefox 160+, desktop | On the device | [Always][ff-local]; there is no server version | [40 languages](https://www.firefox.com/en-US/firefox/160.0/releasenotes/). Downloads [141 MB for English, 785 MB for the rest][ff-models]. English text has [no automatic punctuation](https://bugzilla.mozilla.org/show_bug.cgi?id=2089649) yet. |
| Safari | On the device [if macOS supports that for the language][wk-task], otherwise sent to Apple | None. The page [cannot ask for it][wk-idl] or find out which one was used. | Languages depend on macOS |

- **Safari rules this out as the main method.** It is the default browser on macOS, and we could not promise users that audio stays local.
- Chrome's source was read from its development branch. Google can also switch features on remotely, so the dictation level may already work for some users.
- Chrome hides whether a language is installed until the page asks to install it, and [remembers that per origin][cr-mask]. After a port change, the page has to ask again (**inference**).
- Published accuracy for the browsers' own models was not found, except where the model is public: Firefox uses NVIDIA's Parakeet Realtime EOU 120M for English and Nemotron 3.5 Streaming for other languages.
- **Not checked:** Brave, Opera, Vivaldi and other browsers based on Chrome.

## Dictation built into the operating system

The user starts dictation with a system shortcut, and the text appears in our text field. We write no code, but we also cannot tell where the audio went.

| System | Processed locally? | Details |
| --- | --- | --- |
| macOS Dictation | Usually | Local for [these languages](https://www.apple.com/macos/feature-availability/#on-device-dictation) once their speech model is installed. Otherwise the audio is [sent to Apple](https://www.apple.com/legal/privacy/data/en/ask-siri-dictation/). [Keyboard settings](https://support.apple.com/guide/mac-help/use-dictation-mh40584/mac) shows which applies. Search boxes are not covered. |
| Windows voice typing (Windows + H) | **No** | [Uses Microsoft's online service](https://support.microsoft.com/en-us/windows/use-voice-typing-to-talk-instead-of-type-on-your-pc-fec94565-c4bd-329d-e59a-af033fa5689f) and needs the internet. "Fluid dictation" on Copilot+ PCs corrects the text locally, but the page does not say recognition is local. |
| Windows voice access | Yes | An accessibility tool that [works offline](https://support.microsoft.com/en-us/topic/set-up-voice-access-9fc44e29-12bf-4d86-bc4e-e9bb69df9a0e) after a language download. Needs Windows 11 22H2 or later. |
| Linux | Nothing standard | Ubuntu 26.10 offers Myna, a local tool, as a [preview that is not preinstalled](https://documentation.ubuntu.com/release-notes/26.10/). **Unverified:** whether any other desktop includes dictation. |

macOS also keeps [a history of Dictation interactions](https://www.apple.com/legal/privacy/data/en/ask-siri-dictation/) on the computer. Text dictated that way may therefore exist outside the encrypted Journal. **Unverified:** what the history contains and for how long.

## Microphone access

**It works on localhost.** Browsers allow the microphone only on secure pages, and the standard counts [`127.0.0.0/8` and `localhost`](https://w3c.github.io/webappsec-secure-contexts/#is-origin-trustworthy) as secure even over plain HTTP. [Safari's source](https://github.com/WebKit/WebKit/blob/10475defd5fd6d7b7fe17a7279cd3245f7a8e8c5/Source/WebCore/page/SecurityOrigin.cpp#L89-L107) follows the same rule.

**Permission is remembered per origin, and an origin [includes the port](https://html.spec.whatwg.org/multipage/browsers.html#concept-origin).** `127.0.0.1` and `localhost` also count as different sites.

| Browser | Can permission last? | Survives a port change? |
| --- | --- | --- |
| Chrome | Yes, with [Allow on every visit](https://developer.chrome.com/blog/one-time-permissions) | No. It is [stored with][cr-mic] the [exact origin][cr-origin]. |
| Firefox | Yes, if the user [ticks the box to remember][ff-remember] | No. It is [stored with the host and port][ff-port]. |
| Safari | Yes, if set to Allow in [the site's settings](https://support.apple.com/guide/safari/websites-ibrwe2159f50/mac) | **Unverified** |

A fixed port keeps the permission. The cost is that another program could use the same port while Deer Dairy is closed, and would inherit the microphone permission in that browser (**inference**).

**The browser records, not Deer Dairy.** The operating system's microphone permission therefore belongs to the browser. If the Go program recorded sound itself, it would need its own permission and, on macOS, [a declared reason](https://developer.apple.com/documentation/bundleresources/information-property-list/nsmicrophoneusagedescription).

If the server sends a `Permissions-Policy` header, it must allow `microphone` for our own page.

## What is left on disk

| Step | Risk | How to avoid it |
| --- | --- | --- |
| Recording with `MediaRecorder` | Firefox moves recordings [over about 1 MB][ff-recorder] to a [temporary file][ff-encoder]. Chrome may [write large or older recordings to disk](https://chromium.googlesource.com/chromium/src/+/1333fd6a2997b97f0f96c963b45feacf344c6a0d/storage/browser/blob/README.md). | Collect raw samples in memory with an `AudioWorklet` |
| Upload to the Go program | Go's [`ParseMultipartForm` and `FormFile`](https://pkg.go.dev/net/http#Request.ParseMultipartForm) write large uploads to temporary files | Send the samples as the request body, with a size limit, and read them into memory |
| Transcription | whisper.cpp's server writes a file [only with `--convert`](https://github.com/ggml-org/whisper.cpp/blob/c331e9ca30b539cb5104150cabd654b6d6cd011c/examples/server/server.cpp#L856-L862). LocalAI's Parakeet code uses [a temporary folder](https://github.com/mudler/LocalAI/blob/67c5d12b1340d336c5cbe587e2506f2050414e06/backend/go/parakeet-cpp/goparakeetcpp.go#L1219). | Pass samples straight to the library. transcribe.cpp [takes them from memory](https://github.com/handy-computer/transcribe.cpp/blob/fcdf11ce393741db1bf7a84c9d3b6d74c6684866/include/transcribe.h#L1787-L1790). |
| Logs | Engines print progress, and possibly text, to standard error | Discard the helper's error output, or filter it before logging |
| Browser recognition | Firefox saves audio [only in a debug mode][ff-dump]. **Unverified** for Chrome and Safari. | Do not use it |
| Memory | The system may write memory to swap, hibernation files or crash reports | Cannot be fully prevented |

Speech models expect 16 kHz mono sound. As raw 16-bit samples that is 1.9 MB per minute, small enough to hold in memory.

If the user chooses to keep a recording, it should go through the Journal's encryption like any other attachment.

## Licenses

- **Engines.** GPL-3 accepts code under both [MIT and Apache-2.0](https://www.gnu.org/licenses/license-list.html).
- **Models.** The app reads a model as data, and the user downloads it separately. We think its license does not have to be GPL-compatible (**inference**, not legal advice). It still has to allow use and redistribution, and most require passing on a notice.
- **Safest choices:** Apache-2.0 and MIT, then CC-BY-4.0, which GNU lists as compatible with the GPL.
- **[OpenMDW-1.1](https://openmdw.ai/license/1-1/)** is permissive: keep the license and notices. GNU's list does not mention it.
- **Avoid the [NVIDIA Open Model License](https://www.nvidia.com/en-us/agreements/enterprise-software/nvidia-open-model-license/)** for a model we recommend. It ends automatically if the user bypasses a safety limit, requires following NVIDIA's separate AI terms, and NVIDIA can change it to meet legal requirements.
- **Check each model.** Moonshine's older non-English models are [non-commercial](https://github.com/moonshine-ai/moonshine/blob/d8d8fa29d05ca67441a7719e70099f9f48917a93/LICENSE), and some [Vosk models](https://alphacephei.com/vosk/models) are AGPL or non-commercial.

## Questions still open

1. Should Deer Dairy use a fixed port, so that microphone permission lasts, or a random one, as the local server research recommends?
2. Which languages matter for v1? Cohere Nano covers 14. Nemotron Labs Unified covers 25, including Russian and Ukrainian.
3. Is text after the user stops speaking good enough, or are live words required?
4. Do we ship the engine's official builds, or build it ourselves so that a release can be reproduced?
5. Where is the model hosted: Hugging Face, or a copy in our own releases?
6. Is Windows on Arm supported? transcribe.cpp has no build for it.
7. How well does the recommended pair work in practice? Test it on the author's Mac and on an older Windows laptop, with real dictation.

[m-cohere]: https://github.com/handy-computer/transcribe.cpp/blob/fcdf11ce393741db1bf7a84c9d3b6d74c6684866/docs/models/cohere-transcribe-2.0-nano.md
[m-unified]: https://github.com/handy-computer/transcribe.cpp/blob/fcdf11ce393741db1bf7a84c9d3b6d74c6684866/docs/models/nemotron-labs-unified-asr-0.6b.md
[m-pk-en]: https://github.com/handy-computer/transcribe.cpp/blob/fcdf11ce393741db1bf7a84c9d3b6d74c6684866/docs/models/parakeet-unified-en-0.6b.md
[m-pk-v3]: https://github.com/handy-computer/transcribe.cpp/blob/fcdf11ce393741db1bf7a84c9d3b6d74c6684866/docs/models/parakeet-tdt-0.6b-v3.md
[m-pk-110]: https://github.com/handy-computer/transcribe.cpp/blob/fcdf11ce393741db1bf7a84c9d3b6d74c6684866/docs/models/parakeet-tdt_ctc-110m.md
[m-moon]: https://github.com/handy-computer/transcribe.cpp/blob/fcdf11ce393741db1bf7a84c9d3b6d74c6684866/docs/models/moonshine-streaming-medium.md
[m-w-small]: https://github.com/handy-computer/transcribe.cpp/blob/fcdf11ce393741db1bf7a84c9d3b6d74c6684866/docs/models/whisper-small.md
[m-w-turbo]: https://github.com/handy-computer/transcribe.cpp/blob/fcdf11ce393741db1bf7a84c9d3b6d74c6684866/docs/models/whisper-large-v3-turbo.md
[cr-server]: https://chromium.googlesource.com/chromium/src/+/1333fd6a2997b97f0f96c963b45feacf344c6a0d/content/browser/speech/network_speech_recognition_engine_impl.cc#39
[cr-fail]: https://chromium.googlesource.com/chromium/src/+/1333fd6a2997b97f0f96c963b45feacf344c6a0d/content/browser/speech/speech_recognition_manager_impl.cc#858
[cr-fallback]: https://chromium.googlesource.com/chromium/src/+/1333fd6a2997b97f0f96c963b45feacf344c6a0d/third_party/blink/renderer/modules/speech/speech_recognition.cc#1014
[cr-langs]: https://chromium.googlesource.com/chromium/src/+/1333fd6a2997b97f0f96c963b45feacf344c6a0d/components/soda/soda_installer.cc#41
[cr-dictation]: https://chromium.googlesource.com/chromium/src/+/1333fd6a2997b97f0f96c963b45feacf344c6a0d/media/base/media_switches.cc#863
[cr-mask]: https://chromium.googlesource.com/chromium/src/+/1333fd6a2997b97f0f96c963b45feacf344c6a0d/chrome/browser/speech/on_device_speech_recognition_impl.cc#117
[cr-mic]: https://chromium.googlesource.com/chromium/src/+/1333fd6a2997b97f0f96c963b45feacf344c6a0d/components/content_settings/core/browser/content_settings_registry.cc#176
[cr-origin]: https://chromium.googlesource.com/chromium/src/+/1333fd6a2997b97f0f96c963b45feacf344c6a0d/components/content_settings/core/browser/host_content_settings_map.cc#165
[ff-local]: https://github.com/mozilla-firefox/firefox/blob/dc5e15d9be7e8ee3fc4de7b010fbc7a06a9a07f2/dom/media/webspeech/recognition/SpeechRecognition.cpp#L552
[ff-models]: https://github.com/mozilla-firefox/firefox/blob/dc5e15d9be7e8ee3fc4de7b010fbc7a06a9a07f2/dom/media/webspeech/recognition/models.yaml
[ff-dump]: https://github.com/mozilla-firefox/firefox/blob/dc5e15d9be7e8ee3fc4de7b010fbc7a06a9a07f2/dom/media/webspeech/recognition/SpeechRecognitionParent.cpp#L381
[ff-remember]: https://github.com/mozilla-firefox/firefox/blob/dc5e15d9be7e8ee3fc4de7b010fbc7a06a9a07f2/browser/actors/WebRTCParent.sys.mjs#L1616-L1632
[ff-port]: https://github.com/mozilla-firefox/firefox/blob/dc5e15d9be7e8ee3fc4de7b010fbc7a06a9a07f2/caps/ContentPrincipal.cpp#L172-L182
[ff-recorder]: https://github.com/mozilla-firefox/firefox/blob/dc5e15d9be7e8ee3fc4de7b010fbc7a06a9a07f2/dom/media/MediaRecorder.cpp#L1083
[ff-encoder]: https://github.com/mozilla-firefox/firefox/blob/dc5e15d9be7e8ee3fc4de7b010fbc7a06a9a07f2/dom/media/encoder/MediaEncoder.cpp#L872-L876
[wk-task]: https://github.com/WebKit/WebKit/blob/10475defd5fd6d7b7fe17a7279cd3245f7a8e8c5/Source/WebCore/Modules/speech/cocoa/WebSpeechRecognizerTask.mm#L104-L105
[wk-idl]: https://github.com/WebKit/WebKit/blob/10475defd5fd6d7b7fe17a7279cd3245f7a8e8c5/Source/WebCore/Modules/speech/SpeechRecognition.idl
