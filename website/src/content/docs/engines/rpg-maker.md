---
title: RPG Maker MV/MZ e VX Ace
description: Como o Slime extrai, protege códigos de controle e reinjeta textos em RPG Maker MV, MZ, VX Ace, VX e XP.
---

O Slime oferece suporte de primeira classe para toda a família RPG Maker — tanto os títulos modernos em JSON (`MV` e `MZ`) quanto os títulos clássicos serializados em binário Ruby Marshal (`VX Ace`, `VX` e `XP`).

## RPG Maker MV / MZ (`JSON`, `plugins.js` e menus HTML)

O extrator entende os opcodes de evento nativos em `MapXXX.json`, `CommonEvents.json` e `Troops.json`:

| Opcode | Comando | Como o Slime trata |
| :--- | :--- | :--- |
| `101` / `401` | Show Text | Agrupa linhas de diálogo e preserva o nome do falante no MZ. |
| `102` / `402` | Show Choices | Traduz escolhas preservando condições de plugins (`MPP_ChoiceEX`). |
| `105` / `405` | Scrolling Text | Extrai blocos de texto rolante com quebras intactas. |
| `320` / `324` / `325` | Nome, Apelido e Perfil | Traduz metadados de personagens em eventos. |
| `355` / `655` / `356` / `357` | Script e Plugin Commands | Extrai apenas strings literais seguras dentro de comandos de texto conhecidos (ex.: `D_TEXT`, `mes`). |

Além dos eventos, o Slime processa bancos de dados (`Actors.json`, `Items.json`, `Skills.json`, `Weapons.json`, `Armors.json`, `System.json`), menus HTML de plugins (`data/*.html`) e parâmetros de `js/plugins.js`.

## Códigos inline protegidos automaticamente

- `\V[n]`, `\N[n]`, `\P[n]`, `\G`, `\C[n]`, `\I[n]`, `\M[id]`
- Expressões JS de plugins: `\js<expr>`, `\item<expr>`, `${expr}`
- Condições de escolha no fim da linha: `Texto if(cond)en(cond)`

## RPG Maker VX Ace / VX / XP (`.rvdata2`, `.rvdata`, `.rxdata`)

Em vez de exigir Ruby instalado ou ferramentas externas de dump/load, o Slime inclui um **parser e serializador Ruby Marshal 4.8 em Go puro** (`pkg/extractor/rpgmaker/rvdata`), permitindo traduzir jogos clássicos de forma tão direta quanto MV/MZ.
