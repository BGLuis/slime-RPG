package json

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/model"
)

func buildTestXLSX(t *testing.T, sheetXML string, sharedStringsXML string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	add("xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets></workbook>`)
	add("xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`)
	add("xl/worksheets/sheet1.xml", sheetXML)
	if sharedStringsXML != "" {
		add("xl/sharedStrings.xml", sharedStringsXML)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestMVExtractor_ExternMessageXLSX_InlineStrAndMemoCols(t *testing.T) {
	ext := NewMVExtractor()
	if !ext.CanHandle("www/data/ExternMessage.xlsx") {
		t.Fatal("CanHandle deveria aceitar .xlsx")
	}

	sheet := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>
<row r="1"><c r="A1" s="3" t="inlineStr"><is><t>名前</t></is></c><c r="B1" s="3" t="inlineStr"><is><t>メモ（作業用）</t></is></c><c r="C1" s="3" t="inlineStr"><is><t>1 普通</t></is></c><c r="D1" s="3" t="inlineStr"><is><t>2 クール</t></is></c><c r="E1" s="3" t="inlineStr"><is><t>メモ：色</t></is></c></row>
<row r="2"><c r="A2" s="3" t="inlineStr"><is><t>Menu-Asa-1</t></is></c><c r="B2" s="3" t="inlineStr"><is><t>朝あいさつ</t></is></c><c r="C2" s="5" t="inlineStr"><is><t>:Btype
おはよう！
:Atype:hyoujou[笑顔]
今日も頑張ろう！</t></is></c><c r="D2" s="5" t="inlineStr"><is><t>:Atype
おはようございます。</t></is></c><c r="E2" s="3" t="inlineStr"><is><t>赤</t></is></c></row>
<row r="3"><c r="A3" s="3" t="inlineStr"><is><t>Menu-Ref</t></is></c><c r="B3" s="3" t="inlineStr"><is><t>引用のみ</t></is></c><c r="C3" s="5" t="inlineStr"><is><t>\M[Menu-Asa-1]</t></is></c></row>
</sheetData></worksheet>`

	raw := buildTestXLSX(t, sheet, "")
	segs, err := ext.Extract("www/data/ExternMessage.xlsx", raw)
	if err != nil {
		t.Fatalf("Extract failed: %v", err)
	}

	got := make(map[string]string)
	for _, s := range segs {
		got[s.Source()] = s.ID()
	}
	for _, want := range []string{"おはよう！", "今日も頑張ろう！", "おはようございます。"} {
		if _, ok := got[want]; !ok {
			t.Errorf("faltou extrair %q; obteve %v", want, got)
		}
	}
	for _, unwanted := range []string{"名前", "メモ（作業用）", "朝あいさつ", "赤", "Menu-Asa-1", `\M[Menu-Asa-1]`, ":Btype", ":Atype:hyoujou[笑顔]"} {
		if _, ok := got[unwanted]; ok {
			t.Errorf("não deveria extrair %q", unwanted)
		}
	}
	if len(segs) != 3 {
		t.Fatalf("esperava 3 segmentos, obteve %d: %v", len(segs), got)
	}

	// Sem tradução devolve exatamente o mesmo arquivo
	same, err := ext.Inject("www/data/ExternMessage.xlsx", raw, segs)
	if err != nil || !bytes.Equal(same, raw) {
		t.Fatalf("Inject sem mudanças deveria preservar bytes (err=%v)", err)
	}

	dict := map[string]string{
		"おはよう！":      "Bom dia & olá!",
		"今日も頑張ろう！":   "Vamos dar o nosso melhor hoje!",
		"おはようございます。": "Bom dia.",
	}
	var resolved []*model.Segment
	for _, s := range segs {
		resolved = append(resolved, s.WithTarget(dict[s.Source()]))
	}
	out, err := ext.Inject("www/data/ExternMessage.xlsx", raw, resolved)
	if err != nil {
		t.Fatalf("Inject failed: %v", err)
	}

	parsed, err := parseXLSXSheet(out)
	if err != nil {
		t.Fatalf("resultado não é um xlsx válido: %v", err)
	}
	byRef := make(map[string]string)
	for _, c := range parsed.cells {
		byRef[c.ref] = c.text
	}
	wantC2 := ":Btype\nBom dia & olá!\n:Atype:hyoujou[笑顔]\nVamos dar o nosso melhor hoje!"
	if byRef["C2"] != wantC2 {
		t.Errorf("C2 = %q, esperava %q", byRef["C2"], wantC2)
	}
	if byRef["D2"] != ":Atype\nBom dia." {
		t.Errorf("D2 = %q, esperava %q", byRef["D2"], ":Atype\nBom dia.")
	}
	if byRef["B2"] != "朝あいさつ" || byRef["C3"] != `\M[Menu-Asa-1]` {
		t.Errorf("células intocadas foram alteradas: B2=%q C3=%q", byRef["B2"], byRef["C3"])
	}
}

func TestMVExtractor_ExternMessageXLSX_SharedStrings(t *testing.T) {
	ext := NewMVExtractor()
	sheet := `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>
<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c></row>
</sheetData></worksheet>`
	shared := `<?xml version="1.0" encoding="UTF-8"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" count="2" uniqueCount="2">
<si><t>MSG_01</t></si>
<si><t>こんにちは世界</t></si>
</sst>`

	raw := buildTestXLSX(t, sheet, shared)
	segs, err := ext.Extract("data/ExternMessage.xlsx", raw)
	if err != nil {
		t.Fatalf("Extract failed: %v", err)
	}
	if len(segs) != 1 || segs[0].Source() != "こんにちは世界" {
		t.Fatalf("esperava 1 segmento 'こんにちは世界', obteve %d", len(segs))
	}
	out, err := ext.Inject("data/ExternMessage.xlsx", raw, []*model.Segment{segs[0].WithTarget("Olá mundo")})
	if err != nil {
		t.Fatalf("Inject failed: %v", err)
	}
	parsed, err := parseXLSXSheet(out)
	if err != nil {
		t.Fatalf("xlsx inválido após inject: %v", err)
	}
	var gotB1 string
	for _, c := range parsed.cells {
		if c.ref == "B1" {
			gotB1 = c.text
		}
	}
	if gotB1 != "Olá mundo" {
		t.Errorf("B1 = %q, esperava 'Olá mundo'", gotB1)
	}
	if !strings.Contains(string(parsed.sheetXML), `t="s"`) || len(parsed.shared) != 3 {
		t.Errorf("esperava preservação dos índices originais em sharedStrings (len=%d, xml=%s)", len(parsed.shared), string(parsed.sheetXML))
	}
}
