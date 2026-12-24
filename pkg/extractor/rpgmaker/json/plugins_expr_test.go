package json

import "testing"

// Plugins passam estes parâmetros a eval(): traduzir o nome da variável gera um
// SyntaxError e o jogo congela na primeira mensagem.
func TestPluginParamKeepsExpressionsThatStartWithANumber(t *testing.T) {
	for _, expr := range []string{
		`40 + textSize * \V[1]`,
		`100 + textSize * 10`,
		`\V[1] * textSize`,
		`textSize * \V[1] + 40`,
	} {
		if isTranslatablePluginText(expr, "オート待機フレーム") {
			t.Errorf("expressão %q não pode ser traduzida", expr)
		}
	}

	for _, text := range []string{"1 - Easy", "40 coins + 1 potion", "Active BGM"} {
		if !isTranslatablePluginText(text, "text") {
			t.Errorf("texto visível %q deveria ser traduzido", text)
		}
	}
}
