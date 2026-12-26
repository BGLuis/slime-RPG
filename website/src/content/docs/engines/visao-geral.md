---
title: Matriz e detecção automática
description: Engines de jogos e formatos estruturados suportados nativamente em Go puro pelo Slime.
---

Ao apontar para uma pasta ou arquivo avulso, o detector (`pkg/detector`) analisa a estrutura em ordem determinística para escolher a engine correta sem exigir configuração manual.

## Matriz de compatibilidade

| Engine / Formato | Arquivos reconhecidos | Observações |
| :--- | :--- | :--- |
| **RPG Maker MV / MZ** | `www/data/*.json`, `data/*.json`, `data/*.html`, `js/plugins.js` | Eventos, diálogos, menus de plugins e bancos de dados. |
| **RPG Maker VX Ace / VX / XP** | `Data/*.rvdata2`, `*.rvdata`, `*.rxdata` | Parser binário Ruby Marshal 4.8 em Go puro (sem Ruby). |
| **WOLF RPG Editor** | `.wolf`, `Data/BasicData`, `CommonEvent.dat`, `DataBase.dat`, `*.mps` | Descompressão nativa de arquivos `.wolf` e mapas binários. |
| **Godot 4** | `*.pck` ao lado do executável | Extrai JSON embutido e reescreve o `.pck` com segurança. |
| **Unity** | `StringTable` (`.bundle`), `ANToolkit` (`.tjson`) | Suporte a `Unity.Localization` e `ANToolkit.Localization`. |
| **CSV & JSON genérico** | `*.csv`, `*.json` | Detecção de delimitador/BOM/CRLF e JSON Pointers (RFC 6901). |

## Ordem de detecção

Quando uma pasta contém artefatos de mais de um formato, o detector avalia nesta prioridade:

1. RPG Maker MV / MZ (`System.json`)
2. WOLF RPG (`CommonEvent.dat`, `DataBase.dat`, `.mps`, `.wolf`)
3. RPG Maker VX Ace / XP (`.rvdata2`, `.rxdata`)
4. Unity ANToolkit e Unity Localization (`*_Data`)
5. Godot 4 (`.pck`)
6. CSV e JSON genérico (sinais mais amplos, sempre por último)
