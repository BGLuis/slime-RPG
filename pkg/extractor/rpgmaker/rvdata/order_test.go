package rvdata

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// Um Hash Ruby é percorrido na ordem de inserção: gravar as chaves em outra ordem
// muda o que um script do jogo vê.
func TestRewritingKeepsTheOrderOfTheFile(t *testing.T) {
	for name, body := range map[string]string{
		"hash":                      "{\x08i\x080i\x06Ti\x07F",
		"hash com chaves mistas":    "{\x09i\x080\"\x06bT:\x06aFf\x081.5i\x06",
		"atributos de objeto":       "o:\x08Foo\x08:\x07@c0:\x07@aT:\x07@bF",
		"atributos de string":       "I\"\x06x\x08:\x07@c0:\x07@aT:\x07@bF",
		"atributos após o encoding": "I\"\x06x\x08:\x06ET:\x07@b0:\x07@aF",
	} {
		data := []byte("\x04\x08" + body)
		for range 20 {
			if got := marshal(t, unmarshal(t, data)); !bytes.Equal(got, data) {
				t.Errorf("%s: obteve %q, esperava %q", name, got, data)
				break
			}
		}
	}
}

func TestInjectingTheSameTranslationsGivesTheSameBytes(t *testing.T) {
	for _, name := range []string{"Map001.rvdata2", "Items.rvdata2"} {
		data, err := os.ReadFile(filepath.Join("testdata", "parity", name))
		if err != nil {
			t.Fatal(err)
		}
		outputs := map[string]bool{}
		for range 20 {
			out, _ := translate(t, name, data, upper)
			outputs[string(out)] = true
		}
		if len(outputs) != 1 {
			t.Errorf("%s: %d saídas diferentes em 20 injeções", name, len(outputs))
		}
		if got := marshal(t, unmarshal(t, data)); !bytes.Equal(got, data) {
			t.Errorf("%s: regravar sem traduzir mudou os bytes do arquivo", name)
		}
	}
}

// A extração percorre as chaves ordenadas, e isso não pode reordenar o Hash gravado.
func TestTranslatedHashKeepsTheOrderOfItsKeys(t *testing.T) {
	const infos = "\x04\x08{\x08i\x08o:\x11RPG::MapInfo\x06:\x0a@nameI\"%s\x06:\x06ETi\x060i\x070"
	data := fmt.Appendf(nil, infos, "\x0bCastle")
	want := fmt.Appendf(nil, infos, "\x0eTR:Castle")
	if out, _ := translate(t, "MapInfos.rvdata2", data, upper); !bytes.Equal(out, want) {
		t.Errorf("obteve %q, esperava %q", out, want)
	}
}

func TestTranslatedStringKeepsTheOrderOfItsAttributes(t *testing.T) {
	const item = "\x04\x08o:\x0eRPG::Item\x06:\x0a@nameI\"%s\x08:\x07@c0:\x07@aT:\x07@bF"
	data := fmt.Appendf(nil, item, "\x0bPotion")
	want := fmt.Appendf(nil, item, "\x0eTR:Potion")
	for range 20 {
		if out, _ := translate(t, "Items.rvdata2", data, upper); !bytes.Equal(out, want) {
			t.Fatalf("obteve %q, esperava %q", out, want)
		}
	}
}

func TestAddedAttributesGoLastSortedAndRemovedOnesStayOut(t *testing.T) {
	obj := unmarshal(t, []byte("\x04\x08o:\x08Foo\x08:\x07@z0:\x07@x0:\x07@m0")).(*RubyObject)
	delete(obj.Attributes, "@x")
	obj.Attributes["@b"] = true
	obj.Attributes["@a"] = false
	want := []byte("\x04\x08o:\x08Foo\x09:\x07@z0:\x07@m0:\x07@aF:\x07@bT")
	for range 20 {
		if got := marshal(t, obj); !bytes.Equal(got, want) {
			t.Fatalf("obteve %q, esperava %q", got, want)
		}
	}
}

// Uma chave repetida fica na posição da primeira com o valor da última, como no Ruby.
func TestRepeatedKeysKeepTheFirstPosition(t *testing.T) {
	for name, tc := range map[string]struct{ body, want string }{
		"hash":            {"{\x08i\x080i\x060i\x08T", "{\x07i\x08Ti\x060"},
		"hash com textos": {"{\x07I\"\x06a\x06:\x06ET0I\"\x06a\x06;\x00TT", "{\x06I\"\x06a\x06:\x06ETT"},
		"hash com a mesma chave em outro encoding": {"{\x07I\"\x06\xe9\x06:\x06ET0\"\x06\xe9T", "{\x07I\"\x06\xe9\x06:\x06ET0\"\x06\xe9T"},
		"objeto":           {"o:\x08Foo\x08:\x07@b0:\x07@a0;\x06T", "o:\x08Foo\x07:\x07@bT:\x07@a0"},
		"string":           {"I\"\x06x\x08:\x07@b0:\x07@a0;\x00T", "I\"\x06x\x07:\x07@bT:\x07@a0"},
		"objeto com ivars": {"Io:\x08Foo\x06:\x07@d0\x08:\x07@c0:\x07@a0;\x06T", "o:\x08Foo\x08:\x07@dT:\x07@c0:\x07@a0"},
	} {
		// Um map pequeno costuma sair na ordem de inserção; só muitas leituras mostram o contrário.
		for range 100 {
			if got := marshal(t, unmarshal(t, []byte("\x04\x08"+tc.body))); string(got) != "\x04\x08"+tc.want {
				t.Errorf("%s: obteve %q, esperava %q", name, got, tc.want)
				break
			}
		}
	}
}

// O Ruby 1.9 grava 17 dígitos e, depois de um \0, os bits da mantissa que faltam.
// Reescrever o número mudaria taxas do banco de dados do jogo.
func TestFloatsKeepTheTextOfTheFile(t *testing.T) {
	for _, body := range []string{
		"f\x1c-0.050000000000000003\x00\x99",
		"f\x180.94999999999999995",
		"f\x080.5", "f\x060", "f\x07-0", "f\x08inf", "f\x09-inf", "f\x08nan", "f\x091e20",
		"[\x08f\x0b1.05\x00\x99[\x06i\x06@\x07",
		"{\x06f\x081.5i\x06",
	} {
		data := []byte("\x04\x08" + body)
		if got := marshal(t, unmarshal(t, data)); !bytes.Equal(got, data) {
			t.Errorf("obteve %q, esperava %q", got, data)
		}
	}
}

// Só o mesmo objeto Ruby vira TYPE_LINK. Separar as cópias muda o que o jogo vê
// quando um script altera a string no lugar.
func TestSharedStringsStayShared(t *testing.T) {
	const list = "\x04\x08[\x07o:\x0eRPG::Item\x07:\x0a@nameI\"%s\x06:\x06ET:\x0a@note@\x07o;\x00\x06;\x06@\x07"
	data := fmt.Appendf(nil, list, "\x0bPotion")
	if got := marshal(t, unmarshal(t, data)); !bytes.Equal(got, data) {
		t.Errorf("sem traduzir: obteve %q, esperava %q", got, data)
	}
}

func TestSharedStringIsTranslatedOnce(t *testing.T) {
	const list = "\x04\x08[\x07o:\x0eRPG::Item\x07:\x0a@nameI\"\x0bPotion\x06:\x06ET:\x0a@note@\x07o;\x00\x06;\x06@\x07"
	names := func(out []byte) (first, second, note *RubyString) {
		items := unmarshal(t, out).([]any)
		a, b := items[0].(*RubyObject).Attributes, items[1].(*RubyObject).Attributes
		return a["@name"].(*RubyString), b["@name"].(*RubyString), a["@note"].(*RubyString)
	}

	out, _ := translate(t, "Items.rvdata2", []byte(list), upper)
	first, second, note := names(out)
	if first != second || first.Value != "TR:Potion" || note.Value != "Potion" {
		t.Errorf("mesma tradução: %q e %q (mesmo objeto: %v), nota %q", first.Value, second.Value, first == second, note.Value)
	}

	n := 0
	out, _ = translate(t, "Items.rvdata2", []byte(list), func(string) string { n++; return fmt.Sprint("nome ", n) })
	if first, second, _ := names(out); first.Value != "nome 1" || second.Value != "nome 2" {
		t.Errorf("traduções diferentes: %q e %q", first.Value, second.Value)
	}
}

func TestTextAndNumberKeysAreExtractedInOneOrder(t *testing.T) {
	const infos = "\x04\x08{\x07I\"\x062\x06:\x06ETo:\x11RPG::MapInfo\x06:\x0a@nameI\"\x06B\x06;\x00Ti\x06o;\x06\x06;\x07I\"\x06A\x06;\x00T"
	if _, srcs := translate(t, "MapInfos.rvdata2", []byte(infos), upper); !slices.Equal(srcs, []string{"A", "B"}) {
		t.Errorf("extraiu %q, esperava a ordem das chaves 1 e \"2\"", srcs)
	}
}

// Ligar strings iguais que o arquivo mantém separadas faria um script que altera
// uma delas alterar a outra.
func TestEqualStringsStaySeparateAfterTranslation(t *testing.T) {
	const items = "\x04\x08[\x07o:\x0eRPG::Item\x06:\x0a@nameI\"\x0bPotion\x06:\x06ETo;\x00\x06;\x06I\"\x0bPotion\x06;\x07T"
	out, _ := translate(t, "Items.rvdata2", []byte(items), upper)
	list := unmarshal(t, out).([]any)
	first, second := list[0].(*RubyObject).Attributes["@name"], list[1].(*RubyObject).Attributes["@name"]
	if textOf(first) != "TR:Potion" || textOf(second) != "TR:Potion" || first == second {
		t.Errorf("%q e %q, mesmo objeto: %v", textOf(first), textOf(second), first == second)
	}
}

// Extract e Inject leem o arquivo cada um por si: um endereço de memória no ID
// faria a tradução se perder sem erro.
func TestHashWithObjectKeyIsTranslated(t *testing.T) {
	const items = "\x04\x08{\x06o:\x08Foo\x06:\x07@aI\"\x06k\x06:\x06ETo:\x0eRPG::Item\x06:\x0a@nameI\"\x0bPotion\x06;\x07T"
	out, _ := translate(t, "Items.rvdata2", []byte(items), upper)
	item := unmarshal(t, out).(*RubyHash).Pairs[0].Value.(*RubyObject)
	if got := textOf(item.Attributes["@name"]); got != "TR:Potion" {
		t.Errorf("o nome voltou como %q", got)
	}
}
