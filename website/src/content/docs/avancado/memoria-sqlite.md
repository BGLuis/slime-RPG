---
title: Memória SQLite, TMX e Glossário
description: Persistência local em Go puro com WAL, FTS5, precedência de revisão, glossário travado e exportação TMX.
---

O Slime mantém uma **Translation Memory (TM)** local persistente em SQLite (`modernc.org/sqlite`, 100% Go puro) com **WAL mode** e busca full-text **FTS5**.

## Precedência de status

Nem toda tradução tem o mesmo peso. Ao atualizar um jogo ou trocar de provedor (`--switch-engine`), o Slime respeita esta hierarquia:

```text
locked  >  reviewed  >  machine
```

- **`machine`**: tradução gerada automaticamente por Google, DeepL ou Ollama.
- **`reviewed`**: tradução revisada manualmente por você (preservada ao trocar de provedor).
- **`locked`**: termo travado no glossário ou revisão final — nunca é sobrescrito.

## Comandos da Translation Memory (`slime tm`)

```sh
# Exibe resumo e estatísticas do banco SQLite
slime tm

# Exporta traduções para o formato padrão TMX
slime tm export --src ja --tgt pt --out backup.tmx

# Importa um arquivo TMX marcando as entradas como revisadas
slime tm import --file backup.tmx --status reviewed

# Trava um termo no glossário (ex.: "勇者" sempre vira "Herói")
slime tm glossary --src ja --tgt pt --source "勇者" --target "Herói"
```

## Modo 100% offline (`--memory-only`)

Se você já traduziu o jogo antes ou recebeu um `.tmx` da comunidade, reaplique tudo sem acessar a internet:

```sh
slime translate -i ./AventuraDoSlime --memory-only -s ja -d pt
```
