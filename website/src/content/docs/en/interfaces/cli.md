---
title: Command Line (CLI)
description: Headless CLI commands for batch translation, integrity verification, adoption, and Translation Memory.
---

```sh
# Incremental translation
slime translate -i ./MyGame --service google --from ja --to en

# Pre-flight estimation or structured JSON Lines output
slime translate -i ./MyGame --dry-run
slime translate -i ./MyGame --json

# Offline SQLite reapplication or safe provider switching
slime translate -i ./MyGame --memory-only -s ja -d en
slime translate -i ./MyGame --switch-engine --service deepl -s ja -d en

# Verify integrity or adopt an existing external translation
slime verify ./MyGame --original ./MyGameOriginal
slime adopt ./MyGame --original ./MyGameOriginal -e rpgmaker -s ja -d en

# Asset filenames and SQLite Translation Memory (TMX & glossary)
slime filenames -i ./MyGame/www/img/pictures -s ja -d en
slime tm
slime tm export --src ja --tgt en --out backup.tmx
slime tm import --file backup.tmx --status reviewed
slime tm glossary --src ja --tgt en --source "勇者" --target "Hero"
```
