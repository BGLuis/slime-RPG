---
title: WOLF RPG, Godot 4, Unity & Dados
description: Suporte nativo em Go puro para WOLF RPG Editor, pacotes .pck do Godot 4, Unity Localization/ANToolkit, CSV e JSON.
---

## WOLF RPG Editor (`.wolf`, `.dat`, `.mps`)

O extrator em `pkg/extractor/wolfrpg` trabalha diretamente nos formatos binários da engine:

- Descompressão de arquivos empacotados `.wolf` (incluindo decodificação nativa)
- Eventos comuns (`CommonEvent.dat`), bancos de dados (`DataBase.dat`) e mapas binários (`.mps`)
- Proteção automática de códigos de cor, velocidade e variáveis específicos do WOLF RPG

## Godot 4 (`.pck`)

Para jogos Godot 4 com arquivos JSON de texto empacotados no `.pck` ao lado do executável:

- O Slime localiza automaticamente os packs `.pck`, extrai os dados JSON traduzíveis e reescreve o pacote preservando integridade e backup via hardlinks.

## Unity (`Unity.Localization` e `ANToolkit`)

O extrator `pkg/extractor/unity` reconhece dois ecossistemas muito comuns em jogos indie Unity:

- **Unity.Localization (`StringTable` em `.bundle`)**: lê e reescreve tabelas de strings diretamente nos bundles de localização.
- **ANToolkit.Localization (`.tjson`)**: extrai e reinjeta strings de jogos baseados em ANToolkit.

## CSV e JSON genérico

Também funciona perfeitamente para planilhas de localização e arquivos i18n de sites/aplicativos:

- **CSV:** detecção automática de delimitador, preservação de BOM e quebras de linha `CRLF`.
- **JSON genérico:** endereçamento via **JSON Pointers (RFC 6901)** com proteção de placeholders (`{nome}`, `%s`, `{{var}}`).
