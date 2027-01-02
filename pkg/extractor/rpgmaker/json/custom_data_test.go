package json

import (
	jsonstd "encoding/json"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/model"
)

func TestMVExtractor_CustomDataJSON_CanHandle(t *testing.T) {
	ext := NewMVExtractor()
	for _, wantTrue := range []string{
		"www/data/CompanyTerms.json",
		"data/Setsumei.json",
		"www/data/ShopSet.json",
		"data/ProfileText.json",
	} {
		if !ext.CanHandle(wantTrue) {
			t.Errorf("CanHandle(%q) deveria ser true", wantTrue)
		}
	}
	for _, wantFalse := range []string{
		"www/data/Tilesets.json",
		"www/data/Animations.json",
		"data/CommonEvents - コピー.json",
		"data/Map_invalid.json",
		"www/package.json",
		"CompanyTerms.json",
	} {
		if ext.CanHandle(wantFalse) {
			t.Errorf("CanHandle(%q) deveria ser false", wantFalse)
		}
	}
}

func TestMVExtractor_CustomDataJSON_CompanyTermsAndSetsumei(t *testing.T) {
	ext := NewMVExtractor()

	companyTerms := `{
  "version": 1,
  "terms": {
    "person": "社員",
    "cardTitle": "社員証",
    "lateInspectionSubtitle": "AFTER-WORK INSPECTION"
  },
  "imageTextOverlay": false
}`
	segs, err := ext.Extract("www/data/CompanyTerms.json", []byte(companyTerms))
	if err != nil {
		t.Fatalf("Extract CompanyTerms failed: %v", err)
	}
	got := map[string]bool{}
	for _, s := range segs {
		got[s.Source()] = true
	}
	for _, want := range []string{"社員", "社員証", "AFTER-WORK INSPECTION"} {
		if !got[want] {
			t.Errorf("faltou extrair %q; obteve %v", want, got)
		}
	}

	var resolved []*model.Segment
	for _, s := range segs {
		resolved = append(resolved, s.WithTarget("PT_"+s.Source()))
	}
	out, err := ext.Inject("www/data/CompanyTerms.json", []byte(companyTerms), resolved)
	if err != nil {
		t.Fatalf("Inject CompanyTerms failed: %v", err)
	}
	var parsed map[string]any
	if err := jsonstd.Unmarshal(out, &parsed); err != nil {
		t.Fatalf("JSON inválido após Inject: %v", err)
	}
	terms := parsed["terms"].(map[string]any)
	if terms["cardTitle"] != "PT_社員証" || terms["person"] != "PT_社員" {
		t.Errorf("CompanyTerms injetado incorreto: %v", terms)
	}

	setsumei := `{
  "_説明": "メモ（翻訳しない）",
  "labels": { "next": "次へ ▶", "back": "◀ もどる" },
  "list": [
    {
      "id": "A-Start",
      "memo": "開発用メモ",
      "title": "検査説明｜検査の基本",
      "pages": [
        {
          "head": "検査の流れ",
          "text": ["社員が1人ずつ入ってきます。", "服装を確認します。"],
          "images": [{ "name": "UI-Setsumei-A-1", "x": 0 }]
        }
      ]
    }
  ]
}`
	segs2, err := ext.Extract("www/data/Setsumei.json", []byte(setsumei))
	if err != nil {
		t.Fatalf("Extract Setsumei failed: %v", err)
	}
	got2 := map[string]bool{}
	for _, s := range segs2 {
		got2[s.Source()] = true
	}
	for _, want := range []string{"次へ ▶", "◀ もどる", "検査説明｜検査の基本", "検査の流れ", "社員が1人ずつ入ってきます。", "服装を確認します。"} {
		if !got2[want] {
			t.Errorf("faltou extrair %q; obteve %v", want, got2)
		}
	}
	for _, unwanted := range []string{"メモ（翻訳しない）", "開発用メモ", "A-Start", "UI-Setsumei-A-1"} {
		if got2[unwanted] {
			t.Errorf("não deveria extrair %q", unwanted)
		}
	}
}

func TestMVExtractor_CustomDataJSON_ProfileTextAndTechnicalFiles(t *testing.T) {
	ext := NewMVExtractor()

	profileText := `{
  "_説明": "ツール説明",
  "labels": [
    { "text": "学年", "x": 838, "color": "#370b18", "font": "mplus", "align": "left" },
    { "text": "部活", "x": 838, "color": "#370b18", "font": "mplus", "align": "left" }
  ],
  "values": [
    { "key": "floor", "font": "goth", "align": "left" }
  ],
  "typeNames": { "1": "朗らか", "2": "クール" }
}`
	segs, err := ext.Extract("www/data/ProfileText.json", []byte(profileText))
	if err != nil {
		t.Fatalf("Extract ProfileText failed: %v", err)
	}
	got := map[string]bool{}
	for _, s := range segs {
		got[s.Source()] = true
	}
	for _, want := range []string{"学年", "部活", "朗らか", "クール"} {
		if !got[want] {
			t.Errorf("faltou extrair %q; obteve %v", want, got)
		}
	}
	for _, unwanted := range []string{"ツール説明", "#370b18", "mplus", "left", "floor", "goth"} {
		if got[unwanted] {
			t.Errorf("não deveria extrair técnico %q", unwanted)
		}
	}

	// Arquivo puramente técnico (ex.: HisyoParam.json / TachieTrim.json) não deve extrair nada
	tech := `{"note": "秘書のパラメーター", "look": {"skin": 1, "huku": 99}, "files": {"Body-1": [0, 0, 100, 200]}}`
	techSegs, err := ext.Extract("www/data/HisyoParam.json", []byte(tech))
	if err != nil {
		t.Fatalf("Extract tech failed: %v", err)
	}
	if len(techSegs) != 0 {
		var srcs []string
		for _, s := range techSegs {
			srcs = append(srcs, s.Source())
		}
		t.Errorf("arquivo técnico não deveria gerar segmentos, obteve %s", strings.Join(srcs, ", "))
	}
}
