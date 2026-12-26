---
title: Provedores e Ollama offline
description: Configure Google Translate com rotação de proxies, DeepL Free/Pro ou LLMs locais 100% offline via Ollama.
---

O Slime suporta três famílias de provedores — você pode começar de graça com Google Translate e depois refinar diálogos importantes com DeepL ou Ollama sem perder nada do que já foi revisado.

## Google Translate (padrão)

- **Gratuito e sem chave de API.**
- Inclui um **pool rotativo de proxies** (`pkg/provider/proxy`) ativado por padrão (`USE_PROXY_POOL=true`) que detecta limites `HTTP 429` e troca de rota automaticamente.
- Se você já utiliza VPN própria e prefere desativar o pool de proxies, defina `DISABLE_PROXY_POOL=true`.

## DeepL API (Free e Pro)

Defina sua chave na variável de ambiente `DEEPL_API_KEY`. O Slime detecta automaticamente se a chave é Free (`:fx`) ou Pro:

```sh
export DEEPL_API_KEY="sua-chave-aqui:fx"
slime translate -i ./AventuraDoSlime --service deepl -s ja -d pt
```

## Ollama (LLMs 100% offline com sinopse)

Ideal para privacidade total, zero custo por caractere e diálogos naturais que respeitam o tom e os pronomes da história:

```sh
export OLLAMA_HOST="http://localhost:11434"
export OLLAMA_MODEL="qwen2.5"
export OLLAMA_MAX_REQUESTS="10"

slime translate -i ./AventuraDoSlime --service ollama -s ja -d pt
```

Você também pode personalizar o prompt de sistema (`OLLAMA_CONTEXT_FUNCTION`) e instruções adicionais de estilo (`OLLAMA_CONTEXT_ADDITIONAL`) para guiar o modelo com nomes de personagens e regras do universo do jogo.
