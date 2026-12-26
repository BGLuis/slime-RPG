---
title: Linha de comando (CLI)
description: Referência dos comandos headless, automação, verificação, adoção de traduções e gestão da memória SQLite.
---

A CLI headless foi desenhada para automação, scripts em lote, equipes de tradução e CI.

## Tradução e ciclo de vida

```sh
# Tradução incremental padrão (japonês -> português)
slime translate -i ./MeuJogo --service google --from ja --to pt

# Estimativa prévia sem modificar nenhum arquivo
slime translate -i ./MeuJogo --dry-run

# Saída estruturada em JSON Lines para scripts
slime translate -i ./MeuJogo --json

# Reaplicar traduções da memória SQLite 100% offline
slime translate -i ./MeuJogo --memory-only -s ja -d pt

# Trocar de provedor mantendo entradas revisadas (reviewed) e travadas (locked)
slime translate -i ./MeuJogo --switch-engine --service deepl -s ja -d pt
```

## Verificação e adoção de jogos já traduzidos

```sh
# Audita integridade do jogo traduzido frente ao original
slime verify ./MeuJogo --original ./MeuJogoOriginal

# Importa uma tradução externa existente para a memória SQLite do Slime
slime adopt ./MeuJogo --original ./MeuJogoOriginal -e rpgmaker -s ja -d pt
```

## Nomes de arquivos e memória de tradução (TM)

```sh
# Traduz nomes de arquivos de assets (ex.: figuras em japonês)
slime filenames -i ./MeuJogo/www/img/pictures -s ja -d pt

# Estatísticas e gestão da memória SQLite
slime tm
slime tm export --src ja --tgt pt --out backup.tmx
slime tm import --file backup.tmx --status reviewed
slime tm glossary --src ja --tgt pt --source "勇者" --target "Herói"
```
