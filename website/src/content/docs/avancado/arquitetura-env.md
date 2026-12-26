---
title: Variáveis de ambiente e Arquitetura
description: Referência completa de variáveis de ambiente, comandos Taskfile e arquitetura concorrente em Go puro.
---

## Variáveis de ambiente

| Variável | Descrição | Padrão |
| :--- | :--- | :--- |
| `OLLAMA_HOST` | Endpoint HTTP do servidor Ollama local ou remoto | `http://localhost:11434` |
| `OLLAMA_MODEL` | Modelo Ollama utilizado na tradução | `qwen2.5` |
| `OLLAMA_MAX_REQUESTS` | Máximo de requisições concorrentes ao Ollama | `10` |
| `OLLAMA_CONTEXT_FUNCTION` | Prompt principal de sistema enviado ao Ollama | `-` |
| `OLLAMA_CONTEXT_ADDITIONAL` | Instruções extras de estilo e preservação de tags | `-` |
| `DEEPL_API_KEY` | Chave oficial da API DeepL (Free `:fx` ou Pro) | `-` |
| `USE_PROXY_POOL` | Habilita rotação automática de proxies no Google Translate | `true` |
| `DISABLE_PROXY_POOL` | Força o desligamento do pool de proxies quando `true` | `false` |
| `HTTP_PROXY` / `HTTPS_PROXY` | Proxy HTTP/HTTPS customizado lido pelo runtime Go | `-` |
| `SLIME_LANG` | Sobrescreve o idioma da UI/CLI (`pt-BR` ou `en`) | Locale do sistema |
| `SLIME_DATA_DIR` | Diretório base para dados persistentes | XDG / AppData `slime-rpg` |
| `SLIME_CONFIG_DIR` | Diretório de preferências (`settings.db`) | XDG / AppData `slime-rpg` |
| `SLIME_CACHE_DIR` | Diretório de arquivos de cache | XDG / AppData `slime-rpg` |
| `SLIME_LOG_DIR` | Diretório de arquivos de log | XDG State / `logs` |
| `SLIME_MEMORY_DB` | Caminho explícito para o banco SQLite `memory.db` | `<SLIME_DATA_DIR>/memory.db` |
| `SLIME_SETTINGS_DB` | Caminho explícito para `settings.db` | `<SLIME_CONFIG_DIR>/settings.db` |
| `SLIME_LOG_FILE` | Caminho explícito para `processamento.log` | `<SLIME_LOG_DIR>/processamento.log` |

## Arquitetura em Go puro (`CGO_ENABLED=0`)

O núcleo segue um desenho desacoplado em camadas dentro de `pkg/`:

1. **Apresentação agnóstica (`pkg/ui/native`, `pkg/ui/tui`, `cmd/slime`)**: consome apenas eventos do `EventBus` (`pkg/event`).
2. **Orquestração e Pipeline (`pkg/job`, `pkg/pipeline`)**: cadeia determinística `Cache Lookup -> Get Patterns -> Mask -> Translate -> Unmask -> Fix -> Cache Store`.
3. **Extratores nativos (`pkg/extractor/*`)**: parsers em Go puro para RPG Maker (JSON + Ruby Marshal), WOLF RPG, Godot 4 (`.pck`), Unity, CSV e JSON.
4. **Workspace atômico (`pkg/workspace`)**: gravações em diretório temporário, backups com hardlinks (`os.Link`) e metadados `.slime/meta.json`.

## Comandos do Taskfile

```sh
task              # Compila bin/slime para o sistema atual
task build:all    # Cross-compile Linux (amd64/arm64) e Windows (.exe) sem CGO
task test         # Executa testes unitários com race detector (-race)
task fmt          # Formata arquivos Go
task tidy         # Organiza go.mod e go.sum
task clean        # Remove artefatos compilados
```
