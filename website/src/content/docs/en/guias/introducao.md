---
title: What is Slime?
description: Overview of Slime RPG, a pure-Go open-source localization toolkit for indie games and structured datasets.
---

**Slime** is an open-source toolkit written in **pure Go (zero CGO)** for extracting translatable text, masking control codes and inline script variables (`__XTOK_<n>__`), translating with local SQLite Translation Memory, and safely reinjecting localized strings back into games without breaking dialogues, menus, or saves.

## Who it is for

- **Players:** drop an untranslated Japanese or English RPG folder in, translate in a few clicks, and play in your native language with zero scripting headaches.
- **Fan-translation teams & modders:** keep consistent terminology across hundreds of maps with local SQLite memory (WAL + FTS5), locked glossaries, and TMX import/export.
- **Indie developers:** localize game databases and JSON/CSV datasets in automated headless pipelines (`--dry-run`, `--json`).

## Single binary, three interfaces

| Interface | Command | Best for |
| :--- | :--- | :--- |
| **Native Desktop (GUI)** | `slime --gui` | Dragging folders, checking SQLite cache savings, and translating visually. |
| **Interactive Terminal (TUI)** | `slime` | Live per-file progress, toggling HTTP 429 proxies on the fly, and reviewing lines. |
| **Headless CLI** | `slime translate ...` | Automation, `--dry-run` estimation, `--memory-only` offline runs, and `slime verify`. |
