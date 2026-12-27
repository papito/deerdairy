# Deer Dairy in its own window: prototype report

December 26, 2026

Deer Dairy now runs in its own window on a Mac, as a throwaway prototype. The results are good enough that the [spec](../spec.md) and [plan 6](../../plans/06-desktop-and-packages.md) have been updated. The app's code is unchanged.

## Try it

Quit the copy running in the browser first, otherwise it will just open another tab.

```
open -n "/private/tmp/claude-501/s/456707861708/scratchpad/window/Deer Dairy.app" --args --data-dir ~/deerdairy-test
```

The prototype is in a temporary folder that a restart may clear.

## What worked in the prototype

- Creating a journal, unlocking, writing with formatting, and autosave all worked.
- So did copy, cut, paste, undo and redo from the keyboard.
- The recovery key could be copied, saved and printed. Saving it failed once in the first run, but worked in all three later runs.
- Starting the app again brings back the same window.
- None of the typed text was found in the journal folder, temp files or caches.

## What needed care

If the window simply closes, the last words typed are lost. Locking the journal first fixed that in three out of three tries, and closing still takes only about 0.15 seconds.

## What changed in the spec and plan 6

- macOS and Windows get their own window. Linux keeps the browser.
- **Decided:** closing the window locks the journal, and the app keeps running in the menu bar.
- **Decided:** a Windows PC without Microsoft's WebView2 component falls back to the browser.
- Plan 6 has two new tasks: the Windows window, and rewording texts that mention tabs or "your browser". The old macOS "second double-click" task now covers the whole window.

## Not tried yet

- Windows, the microphone, VoiceOver, Japanese or Chinese input, and macOS 13. The spec lists these as still to confirm.
- The prototype doesn't warn before closing after a failed save. The real version must, and plan 6 says so.
