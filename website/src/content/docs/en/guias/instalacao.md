---
title: Installation
description: Install Slime on Arch Linux (AUR), build locally with Go and Task, or run via Docker.
---

Every distribution ships a single self-contained binary with **GUI**, **TUI**, and **CLI** built in (`CGO_ENABLED=0`, no Python, no Electron).

## Arch Linux (AUR)

Includes desktop shortcuts and the Nemo/Dolphin right-click context menu ("Translate Game Folder"):

```sh
yay -S slime-rpg-bin
```

## Local build (Linux, macOS, Windows)

```sh
git clone https://github.com/BGLuis/slime-RPG.git
cd slime-RPG

# Interactive TUI
task run

# Native Desktop UI
task run:gui

# Install slime, slm, sl, and slime-gui into ~/.local/bin
task install-cli
```

Cross-compile Linux (`amd64`/`arm64`) and Windows (`.exe`) static binaries:

```sh
task build:all
```

## Docker (Headless CLI)

```sh
docker compose build
SLIME_GAMES_DIR=/path/to/games docker compose run --rm slime translate -i /games/MyGame -s ja -d en
```
