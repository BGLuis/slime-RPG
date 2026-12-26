---
title: Desktop App (GUI)
description: Native GPU-drawn desktop interface in pure Go with zero Electron or webview.
---

Slime's native Desktop UI (`egoist/mygo`) draws directly on the GPU in pure Go without Electron or webview overhead.

```sh
slime --gui
```

1. **Open game:** drag the game folder in; Slime auto-detects engine, data directory, and probable source language.
2. **Configure:** pick source/target languages and provider (Google, DeepL, or offline Ollama) while checking SQLite cache hits upfront.
3. **Translate & review:** track per-file progress, lock glossary entries, and play with automatic hardlink backups intact.
