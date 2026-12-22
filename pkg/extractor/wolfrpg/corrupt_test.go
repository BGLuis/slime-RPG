package wolfrpg

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

const hugeCount = 0x7FFFFFFF

func parityFile(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "parity", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// setCountAfter troca a contagem u4 que vem logo depois de marker, que precisa
// aparecer uma única vez para o teste não corromper outro campo.
func setCountAfter(t *testing.T, data, marker []byte, count uint32) []byte {
	t.Helper()
	if n := bytes.Count(data, marker); n != 1 {
		t.Fatalf("o marcador % x aparece %d vezes", marker, n)
	}
	out := bytes.Clone(data)
	binary.LittleEndian.PutUint32(out[bytes.Index(out, marker)+len(marker):], count)
	return out
}

// allocatedBytes mede o que fn aloca. O erro sozinho não prova a correção: numa
// máquina com memória sobrando a alocação gigante passa e só depois a leitura falha.
func allocatedBytes(fn func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

func TestHugeCountsAreRefusedBeforeAllocating(t *testing.T) {
	flags := []byte{0xAB, 0xCD}
	moveData := []byte{0xF1, 0xF2, 0xF3, 0xF4, 0xF5, 0xF6}
	m := &WolfMap{EncodingType: 85, IsUTF8: true, Version: 1, Width: 1, Height: 1, Tiles: make([]byte, 12),
		Events: []*WolfMapEvent{{ID: 1, Name: "EV", Pages: []*WolfMapPage{{
			Flags: flags[0], RouteFlags: flags[1],
			Commands: []*WolfCommand{{
				CID: CodeShowMessage, StringArgs: []string{"こんにちは"},
				MoveData: &WolfMoveData{Unknown: moveData[:5], Flags: moveData[5]},
			}},
		}}}}}
	mps, err := m.Save()
	if err != nil {
		t.Fatal(err)
	}
	m.Attributes = 0x66
	packedMap, err := m.Save()
	if err != nil {
		t.Fatal(err)
	}

	common := parityFile(t, "CommonEvent.dat")
	ce, err := LoadWolfCommonEvents(common)
	if err != nil {
		t.Fatal(err)
	}
	name := NewWriterCoder(ce.IsUTF8)
	name.WriteString(ce.Events[0].Name)
	ce.Magic[10] = 0x93
	packedCommon := ce.Save()

	database := parityFile(t, "DataBase.dat")
	game := parityFile(t, "Game.dat")

	for _, tc := range []struct {
		name, file string
		data       []byte
		marker     []byte
	}{
		{"comandos do evento comum", "CommonEvent.dat", common, name.Bytes()},
		{"corpo comprimido do evento comum", "CommonEvent.dat", packedCommon, ce.Magic},
		{"tipos do banco", "DataBase.dat", database, database[:10]},
		{"configurações do Game.dat", "Game.dat", game, game[:9]},
		{"passos de rota da página", "Map001.mps", mps, flags},
		{"comandos da página", "Map001.mps", mps, append(bytes.Clone(flags), 0, 0, 0, 0)},
		{"passos de rota do comando", "Map001.mps", mps, moveData},
		{"largura do mapa", "Map001.mps", mps, mps[:34]},
		{"corpo comprimido do mapa", "Map001.mps", packedMap, packedMap[:25]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewExtractor().Extract(tc.file, tc.data, "ja"); err != nil {
				t.Fatalf("o arquivo intacto deveria ser lido: %v", err)
			}
			damaged := setCountAfter(t, tc.data, tc.marker, hugeCount)
			var err error
			used := allocatedBytes(func() { _, err = NewExtractor().Extract(tc.file, damaged, "ja") })
			if err == nil {
				t.Error("a contagem gigante deveria virar erro do arquivo")
			}
			if used > 1<<20 {
				t.Errorf("alocou %d bytes para um arquivo de %d", used, len(damaged))
			}
		})
	}
}

// Um registro ocupa 4 bytes por coluna no arquivo e bem mais na memória: aceitar
// tantos registros quantos bytes há no arquivo multiplicaria o tamanho dele.
func TestDatabaseRowCountIsComparedWithTheBytesLeft(t *testing.T) {
	const rows = 10_000
	table := &WolfDatabaseType{Fields: []*WolfDatabaseField{{IndexInfo: fieldIntStart}, {IndexInfo: fieldIntStart}}}
	for range rows {
		table.Data = append(table.Data, &WolfDatabaseData{IntValues: []uint32{1, 2}})
	}
	db := &WolfDatabase{EncodingType: 85, IsUTF8: true, Types: []*WolfDatabaseType{table}}
	data := db.Save()
	if _, err := LoadWolfDatabase(data, nil); err != nil {
		t.Fatalf("o arquivo intacto deveria ser lido: %v", err)
	}

	const countPos = 34 // cabeçalho, número de tipos, separador, campo desconhecido e 2 colunas
	if got := binary.LittleEndian.Uint32(data[countPos:]); got != rows {
		t.Fatalf("a contagem de registros deveria estar em %d, achou %d", countPos, got)
	}
	binary.LittleEndian.PutUint32(data[countPos:], 8*rows)
	var err error
	used := allocatedBytes(func() { _, err = LoadWolfDatabase(data, nil) })
	if err == nil {
		t.Error("mais registros do que cabem no arquivo deveria virar erro")
	}
	if used > 1<<20 {
		t.Errorf("alocou %d bytes para um arquivo de %d", used, len(data))
	}
}

// O tamanho comprimido é somado ao do cabeçalho: perto do limite de 32 bits a
// soma volta a zero e passava pela conferência.
func TestPackedMapSizeDoesNotOverflow(t *testing.T) {
	raw := make([]byte, 64)
	copy(raw, mapMagic)
	binary.LittleEndian.PutUint32(raw[20:], 0x66)
	binary.LittleEndian.PutUint32(raw[29:], 0xFFFFFFF0)
	if _, err := LoadWolfMap(raw); err == nil {
		t.Error("o tamanho além do arquivo deveria virar erro")
	}
}

func TestReadBytesRefusesNegativeLength(t *testing.T) {
	if _, err := NewReaderCoder(make([]byte, 8), true).ReadBytes(-1); err == nil {
		t.Error("um tamanho negativo deveria virar erro")
	}
}

// Os menores elementos possíveis, em quantidade e sem outros dados que dessem
// folga à conta: um tamanho mínimo maior que o real recusaria estes arquivos.
func TestSmallestElementsAreAccepted(t *testing.T) {
	const count = 100
	route := make([]*WolfRouteCommand, count)
	commands := make([]*WolfCommand, count)
	for i := range count {
		route[i], commands[i] = &WolfRouteCommand{}, &WolfCommand{}
	}
	for name, page := range map[string]*WolfMapPage{
		"passos de rota da página":  {Route: route},
		"comandos da página":        {Commands: commands},
		"passos de rota do comando": {Commands: []*WolfCommand{{MoveData: &WolfMoveData{Unknown: make([]byte, 5), Route: route}}}},
	} {
		m := &WolfMap{EncodingType: 85, IsUTF8: true, Version: 1, NoTiles: true,
			Events: []*WolfMapEvent{{ID: 1, Pages: []*WolfMapPage{page}}}}
		raw, err := m.Save()
		if err != nil {
			t.Fatal(err)
		}
		got, err := LoadWolfMap(raw)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if again, _ := got.Save(); !bytes.Equal(again, raw) {
			t.Errorf("%s: o mapa regravado mudou", name)
		}
	}

	// Tipos sem colunas, um deles com registros, que não ocupam nenhum byte.
	db := &WolfDatabase{EncodingType: 85, IsUTF8: true,
		Types: []*WolfDatabaseType{{}, {}, {Data: []*WolfDatabaseData{{}, {}, {}}}}}
	gotDB, err := LoadWolfDatabase(db.Save(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(gotDB.Types) != 3 || len(gotDB.Types[2].Data) != 3 {
		t.Errorf("banco: %d tipos, o último com %d registros", len(gotDB.Types), len(gotDB.Types[len(gotDB.Types)-1].Data))
	}
}

func TestReadCountAcceptsExactlyTheBytesLeft(t *testing.T) {
	data := append([]byte{2, 0, 0, 0}, make([]byte, 8)...)
	if n, err := NewReaderCoder(data, true).readCount(4); n != 2 || err != nil {
		t.Errorf("2 elementos de 4 bytes em 8 bytes: %d, %v", n, err)
	}
	if _, err := NewReaderCoder(data[:11], true).readCount(4); err == nil {
		t.Error("2 elementos de 4 bytes não cabem em 7 bytes")
	}
}
