package rvdata

import (
	"bytes"
	"errors"
	"reflect"
	"runtime"
	"testing"
)

// allocatedBytes mede o que fn aloca. O erro sozinho não prova a correção: numa
// máquina com memória sobrando a alocação gigante passa e só depois a leitura falha.
func allocatedBytes(fn func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

func extractMarshal(body string) error {
	_, err := NewExtractor().Extract("Items.rvdata2", []byte("\x04\x08"+body), "ja")
	return err
}

func TestInvalidCountsAreRefusedBeforeAllocating(t *testing.T) {
	counts := []struct{ name, fixnum string }{
		{"gigante", "\x04\xff\xff\xff\x7f"},
		{"negativa", "\xfa"},
		{"negativa de 4 bytes", "\xfc\x00\x00\x00\x80"},
	}
	for _, tc := range []struct{ name, before, after string }{
		{"string", `"`, ""},
		{"float", "f", ""},
		{"símbolo", ":", ""},
		{"dados de classe própria", "u:\x0aTable", ""},
		{"array", "[", "00"},
		{"hash", "{", "0000"},
		{"atributos de string", "I\"\x06a", ":\x06ET"},
		{"atributos de objeto", "o:\x08Foo", ":\x07@a0"},
	} {
		for _, count := range counts {
			t.Run(tc.name+" "+count.name, func(t *testing.T) {
				var err error
				used := allocatedBytes(func() { err = extractMarshal(tc.before + count.fixnum + tc.after) })
				if err == nil {
					t.Error("a contagem inválida deveria virar erro do arquivo")
				}
				if used > 1<<20 {
					t.Errorf("alocou %d bytes para um arquivo de poucos bytes", used)
				}
			})
		}
	}
}

// Um Hash Ruby aceita um Array como chave; um map Go entra em panic.
func TestHashWithUncomparableKeyIsAnError(t *testing.T) {
	for _, body := range []string{"{\x06[\x000", "{\x06{\x000"} {
		if err := extractMarshal(body); err == nil {
			t.Errorf("%q deveria virar erro do arquivo", body)
		}
	}
}

// O estouro de pilha encerra o processo como a falta de memória.
func TestVeryDeepNestingIsAnError(t *testing.T) {
	for _, token := range []string{"[\x06", "o", "{\x06"} {
		if err := extractMarshal(string(bytes.Repeat([]byte(token), 10*maxDepth))); !errors.Is(err, ErrTooDeep) {
			t.Errorf("%q repetido: %v, esperava ErrTooDeep", token, err)
		}
	}
	nested := string(bytes.Repeat([]byte("[\x06"), 200)) + "0"
	if err := extractMarshal(nested); err != nil {
		t.Errorf("200 níveis cabem num arquivo válido: %v", err)
	}
}

// O Ruby grava no máximo um I por objeto. Com dois, a numeração dos objetos sairia
// deslocada, e um link traria o texto de outro sem nenhum erro.
func TestRepeatedInstanceVariablesTokenIsAnError(t *testing.T) {
	for _, body := range []string{
		"[\x08IIu:\x08Foo\x06z\x00\x06:\x07@b\"\x06x@\x06@\x07",
		"[\x08\"\x06aII@\x06\x06:\x07@b\"\x06x\x06:\x06ET@\x07",
		string(bytes.Repeat([]byte("I"), 10*maxDepth)),
	} {
		if err := extractMarshal(body); !errors.Is(err, ErrUnsupportedToken) {
			t.Errorf("%.40q: %v, esperava ErrUnsupportedToken", body, err)
		}
	}
}

// Um índice de link corrompido pode apontar para o objeto que o contém, e
// percorrer o grafo nunca terminaria.
func TestLinkToEnclosingObjectIsAnError(t *testing.T) {
	for name, body := range map[string]string{
		"array":                        "[\x06@\x00",
		"hash":                         "{\x06i\x00@\x00",
		"objeto":                       "o:\x08Foo\x06:\x07@a@\x00",
		"objeto com ivars":             "Io:\x08Foo\x00\x06:\x07@a@\x00",
		"ivars num link para o objeto": "[\x07o:\x08Foo\x00I@\x06\x06:\x07@a@\x06",
		// O objeto ocupa o índice antes da string que dá o encoding do nome da classe.
		"objeto e classe com encoding":           "oI:\x08Foo\x06:\x0dencoding\"\x0eShift_JIS\x06:\x07@a@\x00",
		"objeto com ivars e classe com encoding": "IoI:\x08Foo\x06:\x0dencoding\"\x0eShift_JIS\x00\x06:\x07@a@\x00",
	} {
		if err := extractMarshal(body); !errors.Is(err, ErrInvalidLink) {
			t.Errorf("%s: %v, esperava ErrInvalidLink", name, err)
		}
	}
	for _, body := range []string{"Io\"\x06a\x00\x06:\x07@a@\x06", "o\"\x06a\x00", "u\"\x06a\x00"} {
		if err := extractMarshal(body); !errors.Is(err, ErrUnsupportedToken) {
			t.Errorf("%q: %v, esperava ErrUnsupportedToken", body, err)
		}
	}
	for name, body := range map[string]string{
		"link para um objeto já lido":         "[\x07[\x00@\x06",
		"nome de classe com encoding":         "[\x07oI:\x08Foo\x06:\x0dencoding\"\x0eShift_JIS\x00@\x07",
		"ivars e nome de classe com encoding": "IoI:\x08Foo\x06:\x0dencoding\"\x0eShift_JIS\x00\x06:\x07@a@\x06",
		"link depois de objeto com ivars":     "[\x07Io:\x08Foo\x00\x06:\x07@ai\x06@\x06",
		"string com link para ela mesma":      "I\"\x06a\x06:\x07@a@\x00",
	} {
		if err := extractMarshal(body); err != nil {
			t.Errorf("%s é válido: %v", name, err)
		}
	}
}

// Cada contagem cabe nos bytes que restam, mas as listas ficam todas abertas ao
// mesmo tempo: reservar o espaço de cada uma multiplicaria o arquivo pela profundidade.
func TestNestedCountsDoNotMultiplyTheFileSize(t *testing.T) {
	for _, token := range []string{"[\x02\x00\x80", "{\x02\x00\x400"} {
		body := bytes.Repeat([]byte(token), maxDepth-1)
		body = append(body, bytes.Repeat([]byte{TypeNil}, 40_000)...)
		var err error
		used := allocatedBytes(func() { err = extractMarshal(string(body)) })
		if err == nil {
			t.Errorf("%q: as listas incompletas deveriam virar erro do arquivo", token)
		}
		if used > 16<<20 {
			t.Errorf("%q: alocou %d bytes para um arquivo de %d", token, used, len(body))
		}
	}
}

// Os menores elementos possíveis: um tamanho mínimo maior que o real recusaria
// estes arquivos.
func TestCountsThatExactlyFillTheFileAreAccepted(t *testing.T) {
	for name, body := range map[string]string{
		"string":   "\"\x08abc",
		"array":    "[\x08000",
		"hash":     "{\x0800T0F0",
		"atributo": "o:\x08Foo\x06;\x000",
	} {
		if err := extractMarshal(body); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestShallowFileWithManyValuesIsNotTooDeep(t *testing.T) {
	list := make([]any, 5*maxDepth)
	if got := unmarshal(t, marshal(t, []any{list, "fim"})).([]any); len(got[0].([]any)) != len(list) || textOf(got[1]) != "fim" {
		t.Errorf("a lista voltou com %d valores", len(got[0].([]any)))
	}
}

// Um link é válido assim que o objeto apontado termina de ser lido, e tem de
// trazer o conteúdo dele: perdê-lo aqui apagaria dados do jogo na regravação.
func TestSharedObjectsKeepTheirContentAfterTranslation(t *testing.T) {
	array := []any{int64(1), int64(2), int64(3)}
	hash := &RubyHash{Pairs: []RubyPair{{int64(7), int64(8)}}}
	str := &RubyString{Value: "abc", RawBytes: []byte("abc"), Attributes: map[string]any{"encoding": int64(1)}, attrOrder: []string{"encoding"}}
	item := &RubyObject{ClassName: "RPG::Item", Attributes: map[string]any{"@name": "Potion"}}
	data := marshal(t, []any{item, array, array, hash, hash, str, str, item})

	out, _ := translate(t, "Items.rvdata2", data, upper)
	got := unmarshal(t, out).([]any)
	for i, want := range []any{array, array, hash, hash, str, str} {
		if !reflect.DeepEqual(got[i+1], want) {
			t.Errorf("posição %d: %+v, esperava %+v", i+1, got[i+1], want)
		}
	}
	if &got[1].([]any)[0] != &got[2].([]any)[0] || got[3] != got[4] || got[5] != got[6] {
		t.Error("o array, o hash e a string compartilhados voltaram como cópias")
	}
	if name := got[7].(*RubyObject).Attributes["@name"]; got[0] != got[7] || textOf(name) != "TR:Potion" {
		t.Errorf("o item compartilhado voltou com o nome %v", name)
	}
}

// O Ruby numera cada objeto antes do nome da classe e dos atributos, menos o de
// classe própria (u), numerado depois dos ivars. Em outra ordem, um link válido
// aponta para o objeto errado, ou para um ainda aberto, e o arquivo é recusado.
func TestLinksFollowTheRubyObjectTable(t *testing.T) {
	const (
		item   = "o:\x0eRPG::Item\x06:\x0a@nameI\"\x0bPotion\x06:\x06ET"
		encSJS = "\x06:\x0dencoding\"\x0eShift_JIS"
	)
	for name, body := range map[string]string{
		"ivars de classe própria":            "[\x07Iu:\x08Foo\x09blob\x07:\x07@af\x081.5:\x07@b@\x06" + item,
		"objeto nos ivars de classe própria": "[\x07Iu:\x08Foo\x09blob\x06:\x07@bo:\x08Bar\x07:\x07@x[\x00:\x07@y@\x07" + item,
		"link para a classe própria":         "[\x08Iu:\x08Foo\x09blob\x06:\x07@af\x081.5@\x07" + item,
	} {
		out, srcs := translate(t, "Items.rvdata2", []byte("\x04\x08"+body), upper)
		if !reflect.DeepEqual(srcs, []string{"Potion"}) {
			t.Errorf("%s: textos %q", name, srcs)
		}
		got := unmarshal(t, out).([]any)
		if last := got[len(got)-1].(*RubyObject); textOf(last.Attributes["@name"]) != "TR:Potion" {
			t.Errorf("%s: o nome voltou como %v", name, last.Attributes["@name"])
		}
		if ud, ok := got[len(got)-2].(*RubyUserDef); !ok || got[0] != any(ud) {
			t.Errorf("%s: o objeto de classe própria voltou como %v", name, got[len(got)-2])
		}
	}

	// Um link não põe nada na tabela, nem quando traz ivars.
	list := unmarshal(t, []byte("\x04\x08[\x09u:\x08Foo\x06a\"\x06xI@\x06\x00@\x07")).([]any)
	if list[2] != list[0] || list[3] != list[1] {
		t.Errorf("ivars num link: %+v", list)
	}
	for name, last := range map[string]string{"hash": "{\x06i\x06", "objeto": "o:\x08Foo\x06:\x07@a"} {
		body := "[\x08\"\x06a" + last + "I@\x06\x06:\x06ET@\x07"
		list := unmarshal(t, []byte("\x04\x08"+body)).([]any)
		if !reflect.DeepEqual(list[2], list[1]) {
			t.Errorf("encoding num link dentro de %s: o link para ele virou %#v", name, list[2])
		}
	}

	// A string do encoding é uma só, e o segundo uso dela é um link.
	data := []byte("\x04\x08[\x08oI:\x08\x83\x41\x42" + encSJS + "\x06:\x07@aI\"\x07\x83\x41\x06;\x06@\x07" + item + "@\x06")
	first := unmarshal(t, data).([]any)
	out, _ := translate(t, "Items.rvdata2", data, func(s string) string { return s })
	for _, got := range [][]any{first, unmarshal(t, out).([]any)} {
		obj, _ := got[0].(*RubyObject)
		if obj == nil || got[2] != any(obj) || obj.ClassName != "\x83AB" {
			t.Fatalf("objeto de classe em Shift_JIS: %+v e %+v", got[0], got[2])
		}
		str, _ := obj.Attributes["@a"].(*RubyString)
		if str == nil || str.Value != "\x83A" {
			t.Fatalf("string em Shift_JIS: %+v", obj.Attributes["@a"])
		}
		if enc, _ := str.Attributes["encoding"].(*RubyString); enc == nil || enc.Value != "Shift_JIS" {
			t.Errorf("encoding da string: %+v", str.Attributes["encoding"])
		}
	}
}

// O nome de um atributo é sempre um símbolo no formato, como o Ruby exige ao ler.
func TestAttributeNameThatIsNotASymbolIsAnError(t *testing.T) {
	for name, body := range map[string]string{
		"objeto": "o:\x08Foo\x06\"\x07@a0",
		"string": "I\"\x06x\x06\"\x07@a0",
	} {
		if err := extractMarshal(body); !errors.Is(err, ErrUnsupportedToken) {
			t.Errorf("%s: %v, esperava ErrUnsupportedToken", name, err)
		}
	}
}
