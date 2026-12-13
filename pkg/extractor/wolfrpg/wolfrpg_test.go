package wolfrpg

import (
	"bytes"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/model"
	"github.com/BGLuis/slime-rpg/pkg/pipeline/masking"
)

func TestLZ4_Roundtrip(t *testing.T) {
	original := []byte("The quick brown fox jumps over the lazy dog. Repeat this string to trigger LZ4 matches! The quick brown fox jumps over the lazy dog.")
	compressed := CompressLZ4(original)
	if len(compressed) == 0 {
		t.Fatalf("compression failed, returned 0 bytes")
	}

	decompressed, err := DecompressLZ4(compressed, len(original))
	if err != nil {
		t.Fatalf("decompression failed: %v", err)
	}

	if !bytes.Equal(original, decompressed) {
		t.Fatalf("decompressed data does not match original")
	}
}

func TestMSVCRandom_And_Crypto(t *testing.T) {
	rng := NewMSVCRandom(12345)
	v1 := rng.Rand(0xFFFF)
	v2 := rng.Rand(0xFFFF)
	if v1 == v2 {
		t.Fatalf("random numbers should vary")
	}

	payload := []byte("secret wolf data block")
	seeds := []uint32{12345, 67890}
	intervals := []int{1, 2}

	encrypted := DecryptDatV1(payload, seeds, intervals)
	decrypted := DecryptDatV1(encrypted, seeds, intervals) // XOR symmetric roundtrip

	if !bytes.Equal(payload, decrypted) {
		t.Fatalf("crypto roundtrip failed")
	}
}

func TestWolfTextFilters(t *testing.T) {
	tests := []struct {
		input    string
		expected bool
	}{
		{"Hello, heroic adventurer!", true},
		{"\\s[1]Wait for me!", true},
		{"BGM/battle_01.ogg", false},
		{"system/window.png", false},
		{"<<GET_MAPEVENT_ID_FROM_NAME>>", false},
		{"se_attack_01", false},
		{"12345", false},
		{"true", false},
		{"■", false},
		{"\\c[2]", false}, // Apenas código de controle
	}

	for _, tt := range tests {
		got := IsTranslatable(tt.input)
		if got != tt.expected {
			t.Errorf("IsTranslatable(%q) = %v, want %v", tt.input, got, tt.expected)
		}
	}
}

func TestWolfMap_ExtractAndInject(t *testing.T) {
	m := &WolfMap{
		EncodingType: 85, // UTF-8
		IsUTF8:       true,
		Attributes:   0,
		Version:      1,
		Width:        10,
		Height:       10,
		NoTiles:      true,
		Events: []*WolfMapEvent{
			{
				ID:   1,
				Name: "Guide NPC",
				X:    5,
				Y:    5,
				Pages: []*WolfMapPage{
					{
						ID: 0,
						Commands: []*WolfCommand{
							{
								CID:        CodeShowMessage,
								Args:       []uint32{0},
								StringArgs: []string{"Welcome to the town of Slimes!"},
							},
							{
								CID:        CodeShowChoices,
								Args:       []uint32{0},
								StringArgs: []string{"Stay a while", "Leave immediately"},
							},
						},
					},
				},
			},
		},
	}

	rawMap, err := m.Save()
	if err != nil {
		t.Fatalf("failed to save wolf map: %v", err)
	}

	ext := NewExtractor()
	if !ext.CanHandle("Map001.mps") {
		t.Fatalf("expected to handle Map001.mps")
	}

	segments, err := ext.Extract("Map001.mps", rawMap, "en")
	if err != nil {
		t.Fatalf("Extract failed: %v", err)
	}

	if len(segments) != 3 {
		t.Fatalf("expected 3 segments (1 message, 2 choices), got %d", len(segments))
	}

	// Resolve translations
	var resolved []*model.Segment
	for _, s := range segments {
		var tr string
		switch s.Source() {
		case "Welcome to the town of Slimes!":
			tr = "Bem-vindo à cidade dos Slimes!"
		case "Stay a while":
			tr = "Ficar um pouco"
		case "Leave immediately":
			tr = "Sair imediatamente"
		}
		resolved = append(resolved, s.WithTarget(tr))
	}

	injectedBytes, err := ext.Inject("Map001.mps", rawMap, resolved, "pt-br")
	if err != nil {
		t.Fatalf("Inject failed: %v", err)
	}

	// Load injected map back
	reloadedMap, err := LoadWolfMap(injectedBytes)
	if err != nil {
		t.Fatalf("failed to load injected map: %v", err)
	}

	cmds := reloadedMap.Events[0].Pages[0].Commands
	if cmds[0].StringArgs[0] != "Bem-vindo à cidade dos Slimes!" {
		t.Errorf("dialogue translation not applied: got %q", cmds[0].StringArgs[0])
	}
	if cmds[1].StringArgs[0] != "Ficar um pouco" || cmds[1].StringArgs[1] != "Sair imediatamente" {
		t.Errorf("choice translations not applied: got %v", cmds[1].StringArgs)
	}
}

func TestWolfMap_LZ4Compression(t *testing.T) {
	m := &WolfMap{
		EncodingType: 85,
		IsUTF8:       true,
		Attributes:   0x66, // Aciona compressão LZ4
		Version:      1,
		Width:        5,
		Height:       5,
		NoTiles:      true,
		Events: []*WolfMapEvent{
			{
				ID:   10,
				Name: "Chest",
				Pages: []*WolfMapPage{
					{
						ID: 0,
						Commands: []*WolfCommand{
							{
								CID:        CodeShowMessage,
								StringArgs: []string{"You found a magical potion!"},
							},
						},
					},
				},
			},
		},
	}

	saved, err := m.Save()
	if err != nil {
		t.Fatalf("failed to save compressed map: %v", err)
	}

	loaded, err := LoadWolfMap(saved)
	if err != nil {
		t.Fatalf("failed to load compressed map: %v", err)
	}

	if len(loaded.Events) != 1 || loaded.Events[0].Name != "Chest" {
		t.Fatalf("loaded map event corrupted after LZ4 roundtrip")
	}
	if loaded.Events[0].Pages[0].Commands[0].StringArgs[0] != "You found a magical potion!" {
		t.Fatalf("loaded command text corrupted after LZ4 roundtrip")
	}
}

func TestWolfFileCoder_ShiftJIS(t *testing.T) {
	writer := NewWriterCoder(false) // ShiftJIS mode
	japaneseText := "スライムRPG"       // "Slime RPG"
	writer.WriteString(japaneseText)

	reader := NewReaderCoder(writer.Bytes(), false)
	readText, err := reader.ReadString()
	if err != nil {
		t.Fatalf("failed to read ShiftJIS string: %v", err)
	}

	if !strings.Contains(readText, "スライムRPG") {
		t.Errorf("ShiftJIS decode mismatch: got %q, want %q", readText, japaneseText)
	}
}

func mapWithCommands(cmds ...*WolfCommand) []byte {
	m := &WolfMap{EncodingType: 85, IsUTF8: true, Version: 1, Width: 1, Height: 1, NoTiles: true,
		Events: []*WolfMapEvent{{ID: 1, Name: "EV", Pages: []*WolfMapPage{{ID: 0, Commands: cmds}}}}}
	raw, err := m.Save()
	if err != nil {
		panic(err)
	}
	return raw
}

func extractedSources(t *testing.T, raw []byte) []string {
	t.Helper()
	segs, err := NewExtractor().Extract("Map001.mps", raw, "ja")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, s := range segs {
		out = append(out, s.Source())
	}
	return out
}

func TestMapCommandsFollowPythonTranslationRules(t *testing.T) {
	raw := mapWithCommands(
		&WolfCommand{CID: CodeStringCondition, Args: []uint32{0}, StringArgs: []string{"Yes please"}},
		&WolfCommand{CID: CodeComment, Args: []uint32{0}, StringArgs: []string{"Developer note here"}},
		&WolfCommand{CID: CodePicture, Args: []uint32{0x00}, StringArgs: []string{"Some picture name"}},
		&WolfCommand{CID: CodePicture, Args: []uint32{0x20}, StringArgs: []string{"Rendered text"}},
		&WolfCommand{CID: CodeSetString, Args: []uint32{0}, StringArgs: []string{"Assigned text", "Second arg text"}},
		&WolfCommand{CID: CodeCallCommonByName, Args: []uint32{0}, StringArgs: []string{"歩行グラフィック：向き変更", "Check it"}},
		&WolfCommand{CID: CodeCallCommonEvent, Args: []uint32{0}, StringArgs: []string{"Param text"}},
	)
	got := extractedSources(t, raw)
	want := []string{"Rendered text", "Assigned text", "Check it", "Param text"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("extraiu %q, esperava %q", got, want)
	}
}

func TestCallByNameNeverRewritesTheEventName(t *testing.T) {
	raw := mapWithCommands(&WolfCommand{CID: CodeCallCommonByName, Args: []uint32{0}, StringArgs: []string{"歩行グラフィック：向き変更", "Check it"}})
	ext := NewExtractor()
	segs, _ := ext.Extract("Map001.mps", raw, "ja")
	var resolved []*model.Segment
	for _, s := range segs {
		resolved = append(resolved, s.WithTarget("Verifique"))
	}
	out, err := ext.Inject("Map001.mps", raw, resolved, "pt")
	if err != nil {
		t.Fatal(err)
	}
	m, err := LoadWolfMap(out)
	if err != nil {
		t.Fatal(err)
	}
	args := m.Events[0].Pages[0].Commands[0].StringArgs
	if args[0] != "歩行グラフィック：向き変更" || args[1] != "Verifique" {
		t.Errorf("argumentos após injeção: %q", args)
	}
}

func TestWolfFiltersFromPythonSuite(t *testing.T) {
	for _, w := range []string{"Attack", "Potion", "Yes", "No", "Wait.", `\c[2]Hello\c[0]`} {
		if !IsTranslatable(w) {
			t.Errorf("%q deveria ser traduzível", w)
		}
	}
	for _, w := range []string{"true", "false", "null", "se_attack_01", "bgm/battle.ogg", `\s[1]`, "SystemFile/[SE]Cancel.ogg\r\n80\r\n100"} {
		if IsTranslatable(w) {
			t.Errorf("%q não deveria ser traduzível", w)
		}
	}
}

// Holy Sword Cecilia: "Recruit/Remove" é uma opção de escolha visível, e
// "Data/BGM" e "Data/SE" são pastas lidas por um evento comum.
func TestUIPairsAreTextButAssetFoldersAreNot(t *testing.T) {
	for _, w := range []string{"Recruit/Remove", "Yes/No", "Sim / Não", "はい/いいえ"} {
		if !IsTranslatable(w) {
			t.Errorf("%q deveria ser traduzível", w)
		}
	}
	for _, w := range []string{"Data/BGM", "Data/SE", `Data\SE`, "SE/Battle", "Picture/Stand"} {
		if IsTranslatable(w) {
			t.Errorf("%q não deveria ser traduzível", w)
		}
	}
}

// Formas do comando Picture (<SQUARE>, <GRADY-226-112>) e moldes de layout feitos
// só de códigos de controle não têm texto: "FRAME" traduzido deixa de desenhar a
// moldura, e o molde volta do tradutor com os códigos corrompidos.
func TestDrawDirectivesAndLayoutTemplatesAreNotText(t *testing.T) {
	for _, w := range []string{
		"<SQUARE>", "<SQUARE>FRAME", "<TRI-UP>FRAME", "<GRADY-226-112>", "<LINE>",
		`<GRADX-\cself[91]\cself[92]-\cself[94]\cself[95]>`,
		`<CUT/X0-\cself[10]/Y0-\cself[21]>\cself[5]`,
		`\><C>\font[\cself[54]]\f[\cself[56]]\-[0]\space[\cself[53]]\N\A-`,
		`\f[30]\E<C>\udb[15:85:0]`,
		".Sav", `\cself[9].sav`, "http://example.com/Game/Title",
	} {
		if IsTranslatable(w) {
			t.Errorf("%q não deveria ser traduzível", w)
		}
	}
	for _, w := range []string{"<C>Start Game", `\E\f[40]\c[2]引数エラー`, "Square", "<はい>", `\f[40]\r[守ってみせる,まもってみせる]──！`} {
		if !IsTranslatable(w) {
			t.Errorf("%q deveria ser traduzível", w)
		}
	}
}

// Códigos sem colchetes chegavam crus ao tradutor, que os apaga ou separa a barra
// da letra ("\ h"); o jogo então mostra o código na tela em vez de aplicá-lo.
func TestMaskHidesBracketlessCodesFromTranslator(t *testing.T) {
	masker := masking.NewMaskerWith(MaskMatchers()...)
	for text, prose := range map[string]string{
		`Nuam...\hChu-pwah\h Smooch\h`:   "Chu-pwah",
		`\E\f[40]\c[2]Argument error\A-`: "Argument error",
		`\-[2]Warrior Maiden\!\>\^`:      "Warrior Maiden",
	} {
		masked, tokens := masker.Mask(text)
		if strings.Contains(masked, `\`) {
			t.Errorf("código exposto ao tradutor: %q -> %q", text, masked)
		}
		if !strings.Contains(masked, prose) {
			t.Errorf("a fala %q sumiu: %q", prose, masked)
		}
		if back, err := masker.Unmask(masked, tokens); err != nil || back != text {
			t.Errorf("ida e volta de %q = %q, %v", text, back, err)
		}
	}
}

// O WOLF RPG 3.5 grava o número de camadas de tiles no cabeçalho do mapa e fecha
// cada comando com um bloco extra. Lido com o layout antigo, tudo depois do
// cabeçalho desalinha e o mapa inteiro fica fora da tradução.
func TestWolf35MapsAreReadAndWrittenBack(t *testing.T) {
	tiles := bytes.Repeat([]byte{1, 2, 3, 4}, 2*1*2)
	m := &WolfMap{EncodingType: 85, IsUTF8: true, Attributes: mapV35, Version: 1, Width: 2, Height: 1,
		Unknown35: 7, Layers: 2, Tiles: tiles,
		Events: []*WolfMapEvent{{ID: 1, Name: "EV", Pages: []*WolfMapPage{{ID: 0, Commands: []*WolfCommand{
			{CID: CodeShowMessage, Args: []uint32{0}, StringArgs: []string{"こんにちは"}, V35Extra: []byte{9, 8}},
			{CID: CodeShowChoices, Args: []uint32{0}, StringArgs: []string{"はい", "いいえ"}},
		}}}}}}
	raw, err := m.Save()
	if err != nil {
		t.Fatal(err)
	}

	ext := NewExtractor()
	segs, err := ext.Extract("Map001.mps", raw, "ja")
	if err != nil || len(segs) != 3 {
		t.Fatalf("segmentos = %v, %v", segs, err)
	}
	out, err := ext.Inject("Map001.mps", raw, []*model.Segment{segs[0].WithTarget("Olá")}, "pt")
	if err != nil {
		t.Fatal(err)
	}
	got, err := LoadWolfMap(out)
	if err != nil {
		t.Fatal(err)
	}
	cmds := got.Events[0].Pages[0].Commands
	if got.Layers != 2 || got.Unknown35 != 7 || !bytes.Equal(got.Tiles, tiles) {
		t.Errorf("cabeçalho 3.5 perdido: camadas=%d campo=%d tiles=%v", got.Layers, got.Unknown35, got.Tiles)
	}
	if cmds[0].StringArgs[0] != "Olá" || !bytes.Equal(cmds[0].V35Extra, []byte{9, 8}) || len(cmds[1].V35Extra) != 0 {
		t.Errorf("comandos após injeção: %q extra=%v / %v", cmds[0].StringArgs, cmds[0].V35Extra, cmds[1].V35Extra)
	}
	if cmds[1].StringArgs[1] != "いいえ" {
		t.Errorf("escolhas desalinhadas: %q", cmds[1].StringArgs)
	}
}
