package dxa

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/fnv"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

const pro35 = 0x3FC

// proKeyFile é um arquivo de chave sintético, no formato do editor Pro. Os
// bytes 3 e 4 fazem o passo de leitura da chave nascer com fator comum com o
// tamanho, o caso em que o editor o ajusta.
func proKeyFile() []byte {
	b := make([]byte, 400)
	for i := range b {
		b[i] = byte(i*i*7 + i*13 + 5)
	}
	b[0], b[3], b[4], b[7], b[19] = 0xA2, 0, 9, 0, 20
	return b
}

// Os valores esperados saíram do código C++ do UberWolf com as mesmas entradas:
// se alguém alterar um passo da cifra, os jogos do editor Pro deixam de abrir.
func TestProPrimitivesMatchUberWolf(t *testing.T) {
	pwd := make([]byte, 15)
	for i := range pwd {
		pwd[i] = byte(3 + i)
	}
	pro := []byte{0x11, 0x22, 0x33, 0x44}
	sum := func(buf []byte) string {
		h := fnv.New64a()
		h.Write(buf)
		return fmt.Sprintf("%016x", h.Sum64())
	}
	for _, c := range []struct {
		version                int
		whole, data, aes, head string
	}{
		{pro35, "b02a98ee5c30afa8", "6d891bd9a70021c1",
			"67060f6447c64336a4aa5cd0e068a6b7b4e8432e19aaac17634c96d1f06fe40c12e4dc487a739712",
			"000102030405060705640e4aba2a500d6b293e771c0e51124d2b0ce4740f1e1fd51a4c4cdf6e932c"},
		{0x3F2, "22330d08c2f08e01", "309aba1c61e9c9c2",
			"fc6192af112e7d49e5b735c1fe2baeded4abb0c0c9e3abfdb32269de084f42f9aab615d193ba02d3",
			"0001020304050607143e920c0d3b140d8c39c877ff4d3f2000116d253a000d2a4919a03c3907c014"},
	} {
		buf := make([]byte, 70000)
		newPosKey(pwd, []byte("abcdefgh"), nil, true, c.version).xor(buf[headerSize:len(buf)-headerSize], headerSize)
		if got := sum(buf); got != c.whole {
			t.Errorf("%#x: fluxo do arquivo inteiro = %s", c.version, got)
		}
		buf = make([]byte, 70000)
		newPosKey(pwd, []byte("abcdefgh"), pro, false, c.version).xor(buf, 0)
		if got := sum(buf); got != c.data {
			t.Errorf("%#x: fluxo dos dados = %s", c.version, got)
		}
		buf = make([]byte, 40)
		newAESCTR(pwd, pro, c.version).xor(buf)
		if got := hex.EncodeToString(buf); got != c.aes {
			t.Errorf("%#x: fluxo AES = %s", c.version, got)
		}
		head := make([]byte, 64)
		for i := range head {
			head[i] = byte(i)
		}
		scrambleHeader(head, pwd, c.version)
		if got := hex.EncodeToString(head[:40]); got != c.head {
			t.Errorf("%#x: cabeçalho = %s", c.version, got)
		}
	}

	if got := v35BodySize(1<<20, pwd, pro, pro35); got != 859 {
		t.Errorf("trecho inicial sob AES = %d", got)
	}

	key, err := proKey(proKeyFile())
	if err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(key); got != "cf894f107595f8adc1d89be4676b32600481f911006a0a59a8" {
		t.Errorf("chave do arquivo de chave = %s", got)
	}
}

// sealPro35 cifra, no esquema do editor Pro 3.5, um contêiner sem chave gravado
// por Write. Todas as camadas são XOR, então cifrar é aplicar os mesmos fluxos.
func sealPro35(t *testing.T, path string, key []byte) {
	t.Helper()
	a, err := Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	entries, nts := a.Entries, int(a.head.nameTableStart)
	a.Close()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	pwd := []byte{9, 200, 31, 4, 77, 150, 2, 63, 240, 18, 5, 121, 90, 33, 7}
	name, tail, _ := bytes.Cut(key, []byte{0})
	pro := tail[:4]

	data := newPosKey(pwd, name, pro, false, pro35)
	for _, e := range entries {
		stored, position := e.dataSize, uint64(0)
		switch {
		case e.huffman:
			stored, position = e.huffSize, e.dataSize
		case e.compressed:
			stored, position = e.pressSize, e.dataSize
		}
		data.xor(b[e.dataStart:e.dataStart+stored], int(position))
	}
	data.xor(b[nts:], 0)

	// A engine passa o AES no trecho inicial e depois nas tabelas, com o mesmo
	// fluxo; num contêiner pequeno os dois se sobrepõem.
	body := int(v35BodySize(int64(len(b)), pwd, pro, pro35))
	aes := newAESCTR(pwd, pro, pro35)
	first, second := make([]byte, body), make([]byte, len(b)-nts)
	aes.xor(first)
	aes.xor(second)
	for i := range min(body, len(b)-headerSize) {
		b[headerSize+i] ^= first[i]
	}
	for i := range second {
		b[nts+i] ^= second[i]
	}
	newPosKey(pwd, name, nil, true, pro35).xor(b[headerSize:len(b)-headerSize], headerSize)

	binary.LittleEndian.PutUint32(b[44:], pro35<<16)
	copy(b[49:], pwd)
	scrambleHeader(b, pwd, pro35)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPro35ContainerOpensWithTheKeyFileNextToIt(t *testing.T) {
	big := make([]byte, 20_000)
	rand.New(rand.NewSource(3)).Read(big)
	// No contêiner pequeno o trecho inicial sob AES (800 bytes ou mais) passa do
	// fim dos dados e alcança as tabelas.
	small := map[string][]byte{}
	for i := 0; i < 40; i++ {
		small[fmt.Sprintf("arquivo-%02d-%x.bin", i, i*2654435761)] = []byte{byte(i), byte(i * 7), byte(i * 13)}
	}
	for name, files := range map[string]map[string][]byte{
		"grande": {
			"Map001.mps":    big,
			"Sub/texto.txt": bytes.Repeat([]byte("[JP]\r\nこんにちは\r\n"), 400),
			"curto.bin":     []byte("xy"),
			"vazio.bin":     {},
		},
		"pequeno": small,
	} {
		t.Run(name, func(t *testing.T) {
			path := writeArchive(t, files)
			key, err := proKey(proKeyFile())
			if err != nil {
				t.Fatal(err)
			}
			sealPro35(t, path, key)

			if _, err := Open(path, nil); !errors.Is(err, ErrUnsupported) {
				t.Fatalf("sem o arquivo de chave o contêiner não pode abrir: %v", err)
			}

			if err := os.WriteFile(filepath.Join(filepath.Dir(path), "Game.wolf"), proKeyFile(), 0o644); err != nil {
				t.Fatal(err)
			}
			a, err := Open(path, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			if len(a.Entries) != len(files) {
				t.Fatalf("entradas = %d, esperava %d", len(a.Entries), len(files))
			}
			for _, e := range a.Entries {
				got, err := a.Read(e)
				if err != nil || !bytes.Equal(got, files[e.Path]) {
					t.Errorf("%s: conteúdo diverge (%v)", e.Path, err)
				}
			}
		})
	}
}

func TestProKeyFileIsRecognizedByNameAndContent(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if !IsProKeyFile(write("Game.wolf", proKeyFile())) {
		t.Error("Game.wolf que não é contêiner é o arquivo de chave")
	}
	if IsProKeyFile(write("Data2.wolf", append([]byte("DX"), make([]byte, 100)...))) {
		t.Error("um contêiner de verdade com nome reservado continua sendo contêiner")
	}
	if IsProKeyFile(write("MapData.wolf", proKeyFile())) {
		t.Error("só os nomes reservados do editor Pro são arquivo de chave")
	}
}

func TestProUnpackNoticeIsNotPartOfTheFile(t *testing.T) {
	content := bytes.Repeat([]byte("dados do jogo "), 50)
	path := writeArchive(t, map[string][]byte{
		"Game.dat": append(bytes.Clone(unpackNotice), content...),
	})
	a, err := Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	got, err := a.Read(a.Entries[0])
	if err != nil || !bytes.Equal(got, content) {
		t.Errorf("o aviso do editor Pro deveria ser removido (%d bytes, %v)", len(got), err)
	}
}

// proContainer grava em dir um contêiner do editor Pro 3.5 com files e, ao
// lado, o arquivo de chave. O cabeçalho sai como o do editor: Huffman só nos
// 12 KB de cada ponta dos arquivos grandes.
func proContainer(t *testing.T, dir string, files map[string][]byte) string {
	t.Helper()
	src := writeArchive(t, files)
	key, err := proKey(proKeyFile())
	if err != nil {
		t.Fatal(err)
	}
	sealPro35(t, src, key)
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	b[48] = 12
	path := filepath.Join(dir, "BasicData.wolf")
	for name, data := range map[string][]byte{path: b, filepath.Join(dir, "Game.wolf"): proKeyFile()} {
		if err := os.WriteFile(name, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// SLIME_PRO35_FIXTURE aponta para a pasta onde regravar o contêiner sintético
// que os testes de outros pacotes usam (../testdata/pro35); sem ela o teste é
// ignorado.
func TestWritePro35Fixture(t *testing.T) {
	dir := os.Getenv("SLIME_PRO35_FIXTURE")
	if dir == "" {
		t.Skip("SLIME_PRO35_FIXTURE não definida")
	}
	files := map[string][]byte{}
	for _, name := range []string{"CommonEvent.dat", "Game.dat", "DataBase.dat", "DataBase.project"} {
		data, err := os.ReadFile(filepath.Join("..", "testdata", "parity", name))
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Ext(name) == ".dat" {
			data = append(bytes.Clone(unpackNotice), data...)
		}
		files[name] = data
	}
	proContainer(t, dir, files)
}

// O motor do editor Pro só lê os arquivos de dados de dentro do contêiner
// cifrado, com o aviso na frente: a tradução precisa voltar para ele sem que os
// outros arquivos mudem.
func TestRewriteSwapsFilesInsideAPro35Container(t *testing.T) {
	random := func(n int, seed int64) []byte {
		b := make([]byte, n)
		rand.New(rand.NewSource(seed)).Read(b)
		return b
	}
	notice := func(b []byte) []byte { return append(bytes.Clone(unpackNotice), b...) }
	original := map[string][]byte{
		"Game.dat":        notice(bytes.Repeat([]byte("jogo original "), 30)),
		"CommonEvent.dat": notice([]byte("eventos originais")),
		"Sub/texto.txt":   bytes.Repeat([]byte("[JP]\r\nこんにちは\r\n"), 400),
		"Map001.mps":      random(20_000, 3),
		"vazio.bin":       {},
		"resto.bin":       []byte("xy"),
	}
	path := proContainer(t, t.TempDir(), original)
	a, err := Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	// 70 KB passam do limite em que o Huffman cobre só as pontas do arquivo.
	replace := map[string][]byte{
		"Game.dat":      random(70_000, 5),
		"Sub/texto.txt": []byte("[JP]\r\nolá\r\n"),
		"vazio.bin":     []byte("agora tem conteúdo"),
		"resto.bin":     {},
	}
	out := filepath.Join(t.TempDir(), "BasicData.wolf")
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Rewrite(f, replace); err != nil {
		t.Fatal(err)
	}
	f.Close()

	if _, err := Open(out, nil); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("o contêiner regravado continua cifrado com a chave do jogo: %v", err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(out), "Game.wolf"), proKeyFile(), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := Open(out, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if len(b.Entries) != len(original) {
		t.Fatalf("entradas = %d, esperava %d", len(b.Entries), len(original))
	}
	for _, e := range b.Entries {
		want, replaced := replace[e.Path]
		if !replaced {
			want = bytes.TrimPrefix(original[e.Path], unpackNotice)
		}
		got, err := b.Read(e)
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s: conteúdo diverge (%d bytes, %v)", e.Path, len(got), err)
		}
		raw, _ := b.read(e)
		if hadNotice := bytes.HasPrefix(original[e.Path], unpackNotice); hadNotice != bytes.HasPrefix(raw, unpackNotice) {
			t.Errorf("%s: aviso do editor Pro presente = %v, no original = %v", e.Path, !hadNotice, hadNotice)
		}
		if e.dataStart%4 != 0 {
			t.Errorf("%s: dados em %d, fora do alinhamento de 4 bytes do editor", e.Path, e.dataStart)
		}
	}

	// Numa segunda tradução o contêiner já tem um arquivo grande regravado, que
	// agora é só copiado.
	again := filepath.Join(filepath.Dir(out), "segunda.wolf")
	f, err = os.Create(again)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Rewrite(f, map[string][]byte{"vazio.bin": []byte("de novo")}); err != nil {
		t.Fatal(err)
	}
	f.Close()
	c, err := Open(again, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, e := range c.Entries {
		if e.Path != "Game.dat" {
			continue
		}
		if got, err := c.Read(e); err != nil || !bytes.Equal(got, replace["Game.dat"]) {
			t.Errorf("Game.dat copiado na segunda regravação diverge (%d bytes, %v)", len(got), err)
		}
	}
}

func TestRewriteRefusesContainersTheEngineWasNotSeenAccepting(t *testing.T) {
	a, err := Open(writeArchive(t, map[string][]byte{"Game.dat": []byte("jogo")}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	var out bytes.Buffer
	if err := a.Rewrite(&out, map[string][]byte{"Game.dat": []byte("x")}); !errors.Is(err, ErrUnsupported) || out.Len() != 0 {
		t.Errorf("contêiner sem a cifra do editor Pro: erro = %v, %d bytes gravados", err, out.Len())
	}
}
