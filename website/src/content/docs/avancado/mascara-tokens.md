---
title: Trava de scripts (__XTOK__)
description: Como o mascaramento determinístico impede que tradutores automáticos ou LLMs quebrem códigos de jogo.
---

Um dos maiores problemas ao traduzir RPGs com scripts genéricos é a corrupção de códigos inline: um tradutor muda `\V[12]` para `\v [12]`, traduz o nome de uma variável ou quebra uma expressão JavaScript embutida — causando travamentos no meio da campanha.

## Como funciona o mascaramento

Antes de enviar qualquer segmento para Google, DeepL ou Ollama, o passo de máscara (`pkg/pipeline/masking`) substitui cada padrão protegido por um token opaco:

```text
1. Original:    \N[1]「\V[12]ゴールドを手に入れた！\C[2]勇者\C[0]よ！」
2. Mascarado:   __XTOK_0__「__XTOK_1__ゴールドを手に入れた！__XTOK_2__勇者__XTOK_3__よ！」
3. Traduzido:   __XTOK_0__ "Você recebeu __XTOK_1__ de ouro! Ó __XTOK_2__Herói__XTOK_3__!"
4. Restaurado:  \N[1] "Você recebeu \V[12] de ouro! Ó \C[2]Herói\C[0]!"
```

## Validação e auto-cura pós-tradução

Depois da tradução retornar, o Slime executa os passos de **Unmask**, **Fix** e validação (`pkg/validator`):

- Confere se todos os tokens `__XTOK_<n>__` voltaram na contagem esperada.
- Corrige pequenos desvios comuns de espaçamento ou caixa gerados por tradutores automáticos.
- Marca segmentos com problemas estruturais como `parcial` para revisão rápida na GUI/TUI, sem corromper o arquivo final do jogo.
