---
title: App Desktop (GUI)
description: Interface gráfica nativa desenhada na GPU em Go puro, sem Electron nem webview.
---

A interface desktop do Slime (`egoist/mygo`) roda direto na GPU em **Go puro (zero CGO)**, sem embutir navegador nem Electron.

## Como abrir

```sh
slime --gui
```

Se instalou via AUR (`slime-rpg-bin`) ou `task install-cli`, você também pode abrir pelo atalho do sistema (`slime-gui`) ou clicar com o botão direito em uma pasta de jogo no Nemo/Dolphin e escolher **"Traduzir Pasta do Jogo"**.

## Fluxo em 4 passos

1. **Abrir jogo:** arraste a pasta do jogo ou escolha uma pasta recente. O Slime detecta engine, diretório de dados e idioma provável automaticamente.
2. **Configurar:** selecione idioma de origem/destino, provedor (Google, DeepL ou Ollama) e veja a **estimativa de cache SQLite** antes de iniciar.
3. **Traduzir:** acompanhe o progresso arquivo a arquivo com indicadores de cache, processamento e eventuais falas parciais.
4. **Revisar e jogar:** corrija termos pontuais, trave entradas no glossário e abra o jogo com backup garantido.
