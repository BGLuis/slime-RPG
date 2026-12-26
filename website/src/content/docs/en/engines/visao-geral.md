---
title: Matrix & Auto-Detection
description: Game engines and structured formats natively supported in pure Go by Slime.
---

Slime automatically inspects a game folder or standalone file in deterministic order (`pkg/detector`) so you rarely need to pass an engine flag manually.

| Engine / Format | Recognized Files | Notes |
| :--- | :--- | :--- |
| **RPG Maker MV / MZ** | `www/data/*.json`, `data/*.json`, `data/*.html`, `js/plugins.js` | Events, dialogues, plugin menus, and system databases. |
| **RPG Maker VX Ace / VX / XP** | `Data/*.rvdata2`, `*.rvdata`, `*.rxdata` | Pure-Go Ruby Marshal 4.8 binary parser (no Ruby needed). |
| **WOLF RPG Editor** | `.wolf`, `Data/BasicData`, `CommonEvent.dat`, `DataBase.dat`, `*.mps` | Native `.wolf` archive unpacking and binary map handling. |
| **Godot 4** | `*.pck` next to the executable | Extracts embedded JSON and rewrites the `.pck` safely. |
| **Unity** | `StringTable` (`.bundle`), `ANToolkit` (`.tjson`) | Supports `Unity.Localization` and `ANToolkit.Localization`. |
| **CSV & Generic JSON** | `*.csv`, `*.json` | Delimiter/BOM/CRLF sniffing and RFC 6901 JSON Pointers. |
