package unity

import (
	"encoding/json"
	"os"
	"testing"
)

func TestSlotForTargetLang(t *testing.T) {
	cases := []struct {
		tgt      string
		override string
		wantFile string
		wantID   int
		wantErr  bool
	}{
		{"pt", "", "es_translation.tjson", 4, false},
		{"pt-BR", "", "es_translation.tjson", 4, false},
		{"es", "", "es_translation.tjson", 4, false},
		{"ru", "", "ru_translation.tjson", 2, false},
		{"ja", "", "ja_translation.tjson", 3, false},
		{"zh-CN", "", "zh-CN_translation.tjson", 1, false},
		{"pt", "ja", "ja_translation.tjson", 3, false},
		{"pt", "ru_translation.tjson", "ru_translation.tjson", 2, false},
		{"pt", "invalid", "", 0, true},
	}
	for _, tc := range cases {
		got, err := SlotForTargetLang(tc.tgt, tc.override)
		if (err != nil) != tc.wantErr {
			t.Fatalf("SlotForTargetLang(%q, %q) err=%v, wantErr=%v", tc.tgt, tc.override, err, tc.wantErr)
		}
		if err == nil && (got.FileName != tc.wantFile || got.LangID != tc.wantID) {
			t.Fatalf("SlotForTargetLang(%q, %q) = %+v, want %s (%d)", tc.tgt, tc.override, got, tc.wantFile, tc.wantID)
		}
	}
}

func TestExtractAndInjectTJSON(t *testing.T) {
	doc := []byte(`{
  "Info": {"Language": 4},
  "Dialogues": [{
    "name": "Intro",
    "guid": "g1",
    "Lines": [{
      "lineId": "l1",
      "originalText": "Hello <b>Zoey</b>!",
      "text": "Hello <b>Zoey</b>!",
      "Choices": [{"choiceId": "c1", "originalText": "Go", "text": "Go"}]
    }]
  }],
  "Items": [{
    "Id": "i1",
    "Name": "Keycard",
    "Description": "Opens door.",
    "TranslatedName": "Keycard",
    "TranslatedDescription": "Opens door."
  }]
}`)
	ext := NewExtractor()
	if !ext.CanHandle("StreamingAssets/Languages/es_translation.tjson") {
		t.Fatal("CanHandle failed for .tjson")
	}
	segs, err := ext.Extract("es_translation.tjson", doc, "en")
	if err != nil {
		t.Fatalf("Extract failed: %v", err)
	}
	if len(segs) != 4 {
		t.Fatalf("expected 4 segments, got %d", len(segs))
	}
	for i, s := range segs {
		segs[i] = s.WithTarget("PT:" + s.Source())
	}
	out, err := ext.Inject("es_translation.tjson", doc, segs, "pt")
	if err != nil {
		t.Fatalf("Inject failed: %v", err)
	}
	var parsed translationJson
	if err := json.Unmarshal(out, &parsed); err != nil {
		t.Fatalf("invalid output json: %v", err)
	}
	if parsed.Dialogues[0].Lines[0].OriginalText != "Hello <b>Zoey</b>!" {
		t.Fatalf("originalText was modified: %q", parsed.Dialogues[0].Lines[0].OriginalText)
	}
	if parsed.Dialogues[0].Lines[0].Text != "PT:Hello <b>Zoey</b>!" {
		t.Fatalf("text not translated: %q", parsed.Dialogues[0].Lines[0].Text)
	}
	if parsed.Items[0].Name != "Keycard" || parsed.Items[0].TranslatedName != "PT:Keycard" {
		t.Fatalf("unexpected item translation: %+v", parsed.Items[0])
	}
}

// SLIME_ANTOOLKIT_GAME aponta para a pasta de um Third Crisis real; sem ela o teste é ignorado.
func TestRealThirdCrisisExtraction(t *testing.T) {
	gameDir := os.Getenv("SLIME_ANTOOLKIT_GAME")
	if gameDir == "" {
		t.Skip("defina SLIME_ANTOOLKIT_GAME")
	}
	dataDir, ok := IsANToolkitGame(gameDir)
	if !ok {
		t.Fatal("IsANToolkitGame returned false")
	}
	raw, err := ExtractTranslationJSON(dataDir, 4)
	if err != nil {
		t.Fatalf("ExtractTranslationJSON failed: %v", err)
	}
	var doc translationJson
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	t.Logf("Dialogues=%d UILocs=%d LocStrings=%d Missions=%d Journals=%d Items=%d Scenes=%d",
		len(doc.Dialogues), len(doc.UILocalizations), len(doc.LocalizedStrings),
		len(doc.Missions), len(doc.JournalEntries), len(doc.Items), len(doc.SceneNames))

	if len(doc.Dialogues) < 1400 || len(doc.UILocalizations) < 500 || len(doc.LocalizedStrings) < 100 ||
		len(doc.Missions) < 40 || len(doc.JournalEntries) < 20 || len(doc.Items) < 300 || len(doc.SceneNames) < 10 {
		t.Fatalf("extracted counts unexpectedly low")
	}
}
