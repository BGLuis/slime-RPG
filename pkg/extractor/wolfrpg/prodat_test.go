package wolfrpg

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/model"
)

// proTestFile é um arquivo sintético com o cabeçalho de proteção do editor Pro 3.5.
func proTestFile(size int) []byte {
	b := make([]byte, size)
	for i := range b {
		b[i] = byte(i*i*3 + i*11 + 7)
	}
	b[1], b[5] = 0x50, 0x57
	return b
}

// Os valores esperados saíram do código C++ do UberWolf com as mesmas entradas:
// se alguém alterar um passo, os dados dos jogos do editor Pro 3.5 viram lixo.
func TestProDataProtectionMatchesUberWolf(t *testing.T) {
	for _, c := range []struct {
		name string
		kind proKind
		size int
		want string
	}{
		{"banco de dados", proDatabase, 1000, "4fcc0e0ed232e10dd5a941c0ea31d2389067558d78286cabf2542ad2c1df7934"},
		{"eventos comuns", proCommonEvent, 180, "fdfb9dd636a492fdc37f586d507034e1d81f8c3f597808f40b468f26ffc92575"},
		{"Game.dat", proGameDat, 5000, "0e7e245668f4a6391d5c763e4f18c07516802b8f12b24c93fad65ec7dfa1f523"},
	} {
		protected := proTestFile(c.size)
		plain, header := proUnprotect(protected, c.kind)
		if sum := sha256.Sum256(plain); hex.EncodeToString(sum[:]) != c.want {
			t.Errorf("%s: conteúdo sem proteção = %x", c.name, sum)
		}
		if !bytes.Equal(proProtect(plain, header, c.kind), protected) {
			t.Errorf("%s: refazer a proteção deveria devolver o arquivo original", c.name)
		}
	}

	// O .project é mascarado com a sequência do gerador da MSVCRT semeado com zero.
	if got := proProject(make([]byte, 4)); !bytes.Equal(got, []byte{0x26, 0x27, 0xF6, 0x85}) {
		t.Errorf("máscara do .project = % x", got)
	}
}

// pro35Database monta um banco no formato do editor Pro 3.5 (corpo em LZ4,
// tipo com rótulo, proteção) e o .project dele, mascarado.
func pro35Database(t *testing.T) (dat, project []byte) {
	t.Helper()
	db := &WolfDatabase{
		HasLeadingZero: true, EncodingType: 85, IsUTF8: true,
		EngineVersion: databasePacked, LastTerminator: databasePacked,
		Types: []*WolfDatabaseType{{
			Unknown1: typeHasLabel, Label: "技能",
			Fields: []*WolfDatabaseField{{IndexInfo: fieldIntStart}, {IndexInfo: fieldStringStart}},
			Data: []*WolfDatabaseData{
				{IntValues: []uint32{7}, StringValues: []string{"敵を一体攻撃する"}},
				{IntValues: []uint32{9}, StringValues: []string{"味方を回復する"}},
			},
		}},
		proHeader: proTestFile(proHeaderSize),
	}
	p := NewWriterCoder(true)
	p.WriteU4(1)
	p.WriteString("技能")
	p.WriteStringArray([]string{"威力", "説明"})
	p.WriteStringArray([]string{"斬撃", "治癒"})
	p.WriteString("")
	p.WriteU4(0)
	for range 4 {
		p.WriteU4(0)
	}
	return db.Save(), proProject(p.Bytes())
}

func TestPro35DatabaseIsTranslatedUnderItsProtection(t *testing.T) {
	dat, project := pro35Database(t)
	if !isProV3(dat) || bytes.Contains(dat, []byte("敵を一体攻撃する")) {
		t.Fatal("o banco de teste deveria estar protegido")
	}
	ext := NewExtractor()
	ext.Dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(ext.Dir, "DataBase.project"), project, 0o644); err != nil {
		t.Fatal(err)
	}

	segs, err := ext.Extract("DataBase.dat", dat, "ja")
	if err != nil {
		t.Fatal(err)
	}
	var sources []string
	for _, s := range segs {
		sources = append(sources, s.Source())
	}
	if want := []string{"敵を一体攻撃する", "味方を回復する"}; !slices.Equal(sources, want) {
		t.Fatalf("extraiu %q, esperava %q", sources, want)
	}

	out, err := ext.Inject("DataBase.dat", dat, []*model.Segment{segs[0].WithTarget("Ataca um inimigo")}, "pt")
	if err != nil {
		t.Fatal(err)
	}
	if !isProV3(out) {
		t.Error("o jogo só lê o banco protegido: a tradução tem de sair protegida")
	}
	db, err := LoadWolfDatabase(out, project)
	if err != nil {
		t.Fatal(err)
	}
	ty := db.Types[0]
	if ty.Name != "技能" || ty.Label != "技能" || db.EngineVersion != databasePacked {
		t.Errorf("tipo %q, rótulo %q, versão %#x", ty.Name, ty.Label, db.EngineVersion)
	}
	if got := []string{ty.Data[0].StringValues[0], ty.Data[1].StringValues[0]}; !slices.Equal(got, []string{"Ataca um inimigo", "味方を回復する"}) {
		t.Errorf("textos após a injeção = %q", got)
	}
	if ty.Data[0].IntValues[0] != 7 || ty.Data[1].IntValues[0] != 9 {
		t.Errorf("inteiros após a injeção = %v %v", ty.Data[0].IntValues, ty.Data[1].IntValues)
	}
}

func TestPro35CommonEventsAreTranslatedUnderTheirProtection(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "parity", "CommonEvent.dat"))
	if err != nil {
		t.Fatal(err)
	}
	ext := NewExtractor()
	plainSegs, err := ext.Extract("CommonEvent.dat", data, "ja")
	if err != nil || len(plainSegs) == 0 {
		t.Fatalf("arquivo de exemplo: %d segmentos, %v", len(plainSegs), err)
	}

	ce, err := LoadWolfCommonEvents(data)
	if err != nil {
		t.Fatal(err)
	}
	ce.IsUTF8 = true
	ce.Magic = append(bytes.Clone(proCommonEvent.magic), 0xCC)
	ce.proHeader = proTestFile(proHeaderSize)
	protected := ce.Save()
	if !isProV3(protected) {
		t.Fatal("os eventos de teste deveriam estar protegidos")
	}

	segs, err := ext.Extract("CommonEvent.dat", protected, "ja")
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != len(plainSegs) {
		t.Fatalf("extraiu %d segmentos do arquivo protegido e %d do arquivo comum", len(segs), len(plainSegs))
	}
	for i := range segs {
		if segs[i].ID() != plainSegs[i].ID() || segs[i].Source() != plainSegs[i].Source() {
			t.Fatalf("segmento %d: %q/%q, esperava %q/%q", i, segs[i].ID(), segs[i].Source(), plainSegs[i].ID(), plainSegs[i].Source())
		}
	}

	out, err := ext.Inject("CommonEvent.dat", protected, []*model.Segment{segs[0].WithTarget("Olá")}, "pt")
	if err != nil {
		t.Fatal(err)
	}
	if !isProV3(out) {
		t.Error("o jogo só lê os eventos protegidos: a tradução tem de sair protegida")
	}
	again, err := ext.Extract("CommonEvent.dat", out, "ja")
	if err != nil || len(again) != len(segs) {
		t.Fatalf("reextração: %d segmentos, %v", len(again), err)
	}
	if again[0].Source() != "Olá" || again[len(again)-1].Source() != segs[len(segs)-1].Source() {
		t.Errorf("após a injeção: primeiro %q, último %q", again[0].Source(), again[len(again)-1].Source())
	}
}

func TestPro35GameDatKeepsProtectionAndSizeField(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "parity", "Game.dat"))
	if err != nil {
		t.Fatal(err)
	}
	g, err := LoadWolfGameDat(data)
	if err != nil {
		t.Fatal(err)
	}
	title := g.Title
	g.HasLeadingZero, g.EncodingType, g.IsUTF8 = true, 85, true
	g.proHeader = proTestFile(proHeaderSize)
	protected := g.Save()
	if !isProV3(protected) {
		t.Fatal("o Game.dat de teste deveria estar protegido")
	}

	g, err = LoadWolfGameDat(protected)
	if err != nil {
		t.Fatal(err)
	}
	if g.Title != title {
		t.Errorf("título = %q, esperava %q", g.Title, title)
	}
	g.Font = "Tahoma"
	out := g.Save()
	if !isProV3(out) {
		t.Error("o Game.dat regravado deveria continuar protegido")
	}
	g, err = LoadWolfGameDat(out)
	if err != nil {
		t.Fatal(err)
	}
	// Num jogo real do editor Pro 3.5 o campo vale o tamanho do arquivo protegido menos um.
	if got := binary.LittleEndian.Uint32(g.Rest); int(got) != len(out)-1 {
		t.Errorf("tamanho gravado no arquivo = %d, arquivo tem %d bytes", got, len(out))
	}
	if g.Font != "Tahoma" {
		t.Errorf("fonte = %q", g.Font)
	}
}
