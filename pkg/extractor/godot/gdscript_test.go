package godot

import (
	"bytes"
	"encoding/binary"
	"slices"
	"testing"

	"github.com/klauspost/compress/zstd"
)

// gdsc monta um GDScript compilado (tokenizador v101) com as constantes dadas,
// já codificadas como Variant; compress grava o corpo em zstd, como o exportador.
func gdsc(t *testing.T, compress bool, constants ...[]byte) []byte {
	t.Helper()
	le := binary.LittleEndian
	var body bytes.Buffer
	for _, v := range []uint32{1, uint32(len(constants)), 0, 0} {
		_ = binary.Write(&body, le, v)
	}
	_ = binary.Write(&body, le, uint32(3))
	for _, r := range "foo" {
		var c [4]byte
		le.PutUint32(c[:], uint32(r))
		for i := range c {
			c[i] ^= 0xb6
		}
		body.Write(c[:])
	}
	for _, c := range constants {
		body.Write(c)
	}
	body.Write(scriptTail)

	var out bytes.Buffer
	out.WriteString("GDSC")
	_ = binary.Write(&out, le, uint32(gdscVersion))
	if !compress {
		_ = binary.Write(&out, le, uint32(0))
		out.Write(body.Bytes())
		return out.Bytes()
	}
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = binary.Write(&out, le, uint32(body.Len()))
	out.Write(enc.EncodeAll(body.Bytes(), nil))
	return out.Bytes()
}

// scriptTail faz as vezes dos mapas de linha e dos tokens, que vêm depois das
// constantes e referem-se a elas pelo índice.
var scriptTail = []byte("\x01\x00\x00\x00tokens")

func variant(header uint32, payload ...[]byte) []byte {
	b := binary.LittleEndian.AppendUint32(nil, header)
	for _, p := range payload {
		b = append(b, p...)
	}
	return b
}

func vstr(s string) []byte {
	b := binary.LittleEndian.AppendUint32(nil, uint32(len(s)))
	b = append(b, s...)
	return append(b, make([]byte, (4-len(s)%4)%4)...)
}

func TestCompiledScriptStringsReadsTheConstantTable(t *testing.T) {
	u32 := func(v uint32) []byte { return binary.LittleEndian.AppendUint32(nil, v) }
	constants := [][]byte{
		variant(variantInt, u32(7)),
		variant(variantFloat|variantFlag64, make([]byte, 8)),
		variant(variantString, vstr("攻撃")),
		variant(variantNil),
		variant(variantStringName, vstr("拘束")),
		variant(variantNodePath, u32(0x80000001), u32(0), u32(0), vstr("Label")),
		variant(variantString, vstr("%dターン眠らせる")),
	}
	want := []string{"攻撃", "拘束", "%dターン眠らせる"}
	for _, compress := range []bool{false, true} {
		got, err := ScriptStrings("scripts/hub.gdc", gdsc(t, compress, constants...))
		if err != nil {
			t.Fatalf("compress=%v: %v", compress, err)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("compress=%v: got %q, want %q", compress, got, want)
		}
	}
}

func TestCompiledScriptStringsRefusesWhatItCannotRead(t *testing.T) {
	vector2 := variant(5, make([]byte, 8))
	if _, err := ScriptStrings("a.gdc", gdsc(t, false, vector2)); err == nil {
		t.Fatal("tipo de constante desconhecido deveria falhar, não ser pulado às cegas")
	}
	old := gdsc(t, false)
	binary.LittleEndian.PutUint32(old[4:], 100)
	if _, err := ScriptStrings("a.gdc", old); err == nil {
		t.Fatal("versão de tokenizador diferente deveria falhar")
	}
}

func TestSourceScriptStrings(t *testing.T) {
	src := "var a = \"攻撃\"\nif tag == 'pool' and x == &\"拘束\":\n\tprint(\"say \\\"hi\\\"\")\n"
	got, err := ScriptStrings("scripts/main.gd", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"攻撃", "pool", "拘束", `say \"hi\"`}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestEncodeReplacesOnlyTheChosenStringConstants(t *testing.T) {
	u32 := func(v uint32) []byte { return binary.LittleEndian.AppendUint32(nil, v) }
	constants := [][]byte{
		variant(variantString, vstr("攻撃")),
		variant(variantInt, u32(7)),
		variant(variantStringName, vstr("拘束")),
		variant(variantString, vstr("%dターン")),
	}
	for _, compress := range []bool{false, true} {
		sc, err := parseScript(gdsc(t, compress, constants...))
		if err != nil {
			t.Fatal(err)
		}
		// StringName (índice 2) é nome de sinal, de propriedade: não se troca.
		out, err := sc.encode(map[int]string{0: "Ataque", 2: "Restrição", 3: "%d turnos"})
		if err != nil {
			t.Fatal(err)
		}
		want := gdsc(t, false,
			variant(variantString, vstr("Ataque")),
			constants[1],
			constants[2],
			variant(variantString, vstr("%d turnos")),
		)
		if got := decoded(t, out); !bytes.Equal(got, want[12:]) {
			t.Fatalf("compress=%v: corpo regravado\n got %x\nwant %x", compress, got, want[12:])
		}
		if (binary.LittleEndian.Uint32(out[8:]) != 0) != compress {
			t.Fatalf("compress=%v: o script tem de sair com a mesma compressão", compress)
		}
	}
}

// decoded devolve o corpo de um .gdc, descomprimido se preciso.
func decoded(t *testing.T, data []byte) []byte {
	t.Helper()
	size := binary.LittleEndian.Uint32(data[8:])
	if size == 0 {
		return data[12:]
	}
	dec, err := zstd.NewReader(nil)
	if err != nil {
		t.Fatal(err)
	}
	body, err := dec.DecodeAll(data[12:], nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) != int(size) {
		t.Fatalf("tamanho declarado %d, corpo %d", size, len(body))
	}
	return body
}
