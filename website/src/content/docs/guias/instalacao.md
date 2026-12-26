---
title: Instalação
description: Instale o Slime no Arch Linux (AUR), Windows, compilando em Go puro ou via Docker.
---

Todas as formas de distribuição entregam o mesmo binário único contendo **GUI**, **TUI** e **CLI**, sem depender de Python, Electron ou toolchains C/C++ (`CGO_ENABLED=0`).

## Arch Linux (AUR)

O pacote pré-compilado instala o executável, atalhos de área de trabalho e a ação de menu de contexto **"Traduzir Pasta do Jogo"** no Nemo e no Dolphin:

```sh
yay -S slime-rpg-bin
```

## Compilar localmente (Linux, macOS e Windows)

### Pré-requisitos

- [Go](https://go.dev/dl/) 1.27.3+
- [Task](https://taskfile.dev/installation/) v3
- [Ollama](https://ollama.com/download) *(opcional, para tradução 100% offline)*

### Passos

```sh
git clone https://github.com/BGLuis/slime-RPG.git
cd slime-RPG

# Compila e abre a TUI interativa
task run

# Compila e abre o App Desktop nativo (GUI)
task run:gui

# Instala slime, slm, sl e slime-gui em ~/.local/bin
task install-cli
```

Para gerar binários cross-compilados para Linux (`amd64`/`arm64`) e Windows (`.exe`) sem CGO:

```sh
task build:all
```

## Docker (CLI headless)

Se não quiser instalar Go na máquina, monte a pasta dos seus jogos no container:

```sh
docker compose build
SLIME_GAMES_DIR=/caminho/para/jogos docker compose run --rm slime translate -i /games/MeuJogo -s ja -d pt
```
