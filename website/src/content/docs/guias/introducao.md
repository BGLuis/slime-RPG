---
title: O que é o Slime
description: Visão geral do Slime RPG, toolkit open-source em Go puro para traduzir jogos indie e datasets sem quebrar scripts.
---

O **Slime** é um toolkit open-source escrito em **Go puro (zero CGO)** criado para extrair textos traduzíveis, proteger códigos de controle e variáveis de script (`__XTOK_<n>__`), traduzir automaticamente com memória local SQLite e reinjetar tudo de volta no jogo sem corromper diálogos, menus ou saves.

## Para quem foi feito

- **Jogadores:** arraste a pasta de um RPG em japonês ou inglês, traduza com poucos cliques e jogue no seu idioma sem mexer em código.
- **Equipes de fan-translation e modders:** mantenha consistência terminológica em centenas de mapas com memória SQLite (WAL + FTS5), glossário travado e exportação/importação TMX.
- **Desenvolvedores indie:** localize arquivos de jogo e planilhas/JSONs de interface em pipelines automatizados via CLI (`--dry-run`, `--json`).

## Um binário único, três interfaces

Todo o núcleo de extração, máscara e tradução fica isolado em `pkg/` e alimenta três interfaces no mesmo executável:

| Interface | Comando | Melhor uso |
| :--- | :--- | :--- |
| **Desktop nativo (GUI)** | `slime --gui` | Arrastar pastas, ver estimativa de cache e traduzir sem linha de comando. |
| **Terminal interativo (TUI)** | `slime` | Acompanhar progresso por arquivo, alternar proxies HTTP 429 ao vivo e revisar falas. |
| **CLI headless** | `slime translate ...` | Automação, scripts, `--dry-run`, `--memory-only` e verificação `slime verify`. |

## Fluxo não destrutivo

Antes de gravar qualquer arquivo modificado, o Slime cria um backup usando **hardlinks** para mídia pesada (áudio, CGs e imagens), evitando duplicar gigabytes no disco, e registra hashes SHA-256 em `.slime/meta.json` para auditoria posterior.
