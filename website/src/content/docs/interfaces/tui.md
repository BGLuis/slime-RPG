---
title: Terminal interativo (TUI)
description: Interface reativa no terminal construída com Bubble Tea e Lip Gloss.
---

A TUI do Slime utiliza `charmbracelet/bubbletea`, `bubbles` e `lipgloss`, orientada a eventos concorrentes assíncronos.

## Como abrir

Execute `slime` sem argumentos dentro ou fora da pasta de um jogo:

```sh
slime
```

## Recursos principais na TUI

- **Detecção instantânea na pasta atual:** se o terminal já estiver dentro de um jogo reconhecido, o Slime oferece abrir direto.
- **Progresso ao vivo por arquivo:** barras de progresso, contagem de segmentos vindos da memória SQLite e destaque para falas que precisaram de revisão.
- **Recuperação de HTTP 429 sem reiniciar:** caso o Google Translate limite o IP durante uma tradução longa, ative a rotação de proxies direto pelo teclado.
- **Revisão interativa:** inspecione texto original (incluindo caracteres CJK com cálculo correto de largura de célula) lado a lado com a tradução e salve correções como `reviewed` ou `locked`.
