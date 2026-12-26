# Step 7: Speech to text

## In plain words

You press a button and talk, and your words appear in the entry. Everything happens on your own computer, and the recording is thrown away. It is an extra: the app is complete without it, so it comes late and can wait.

## Goals

- Speech becomes ordinary text at the cursor.
- Audio never leaves the computer and is never written to disk.
- A crash in the speech engine cannot harm the journal.

## Before starting

- Step 6 is finished, because the speech program is part of the packages.
- **By hand, before group B:** the trial in task 1 has a clear result, and the author agrees to publish a copy of the chosen model, with its license, in the project's GitHub releases.
- Read "Speech to text", "Settings", "Logging", the speech parts of "Architecture", and "Tests" in the [spec](../docs/spec.md).
- Each task is one commit with its tests. Task 1 stays on its own branch.
- Every task logs the events the spec lists for what it builds, and adds its feature to the test from step 1 that searches the disk for readable text.
- A real journal exists by now. New stored settings need a new content version and an upgrade step. If no earlier change needed an upgrade, this step also builds the upgrade mechanism that the spec describes under "Upgrades".

## Decisions made here

- **The engine is built from source in CI,** at a fixed version. Its ready-made files cannot be rebuilt by others.
- **The speech program and the app talk through pipes,** so nothing else on the computer can connect to it.

## Tasks

### Group A: The trial

1. **Try the engine with real dictation.** A throwaway program with transcribe.cpp and the Cohere model, on the author's Mac and an older Windows laptop. Try the same recordings with Whisper Small.
   *Done when* time and mistakes are written down for both. The Cohere model stays if one minute of speech takes at most 15 seconds and the text needs little correction. If neither model is good enough, stop here and ask the author.

### Group B: The speech program

2. **Turn audio into text in a separate program.** `cmd/deerdairy-speech` loads the engine and model, reads samples from a pipe and returns text.
   *Done when* a recorded sentence comes back as the expected words on the author's Mac. The other systems follow in task 5.
3. **Run it from the app.** `speech` starts it when needed, stops it when idle, gives up after a time limit and starts again after a crash. Its own output is discarded. A test version returns fixed text.
   *Done when* stopping the speech program at any moment leaves the journal working and shows a clear message.
4. **Download the model on request.** Fixed address, size and SHA-256, checked after downloading and before each use. Can be stopped, continued and deleted.
   *Done when* a changed file is refused, and nothing is downloaded before the writer agrees.
5. **Build and package it.** For each supported system, signed with the app on macOS.
   *Done when* the installed app turns the same recorded sentence into the expected words on every supported system. On Windows on Arm and on Linux without glibc, the feature says that it is not available there.

### Group C: Dictating

6. **Record in the page.** Samples in memory only, up to 10 minutes, with a clear sign that recording is on. Recording counts as activity.
   *Done when* locking or leaving the entry stops the recording, and refusing the microphone is explained.
7. **Insert the text.** Sent in the request body, held in memory, added at the cursor as one step that can be undone. Trying again is possible until the writer leaves the entry.
   *Done when* a failed transcription loses neither the recording nor the entry's text.
8. **Add the settings.** Turn on, languages, size and source of the model, delete it, and the note about Windows + H.
   *Done when* turning the feature off also offers to delete the model.

### Group D: Proof

9. **Check that nothing is left behind.** Dictate recognizable words, then search the data folder, logs and temporary folders for the text and the audio.
   *Done when* nothing is found, also after a crash of the speech program.

## By hand

- Dictate for a few days, in each language the author uses. The model covers 14 languages.

## Not in this step

Words that appear while speaking, and keeping recordings.
