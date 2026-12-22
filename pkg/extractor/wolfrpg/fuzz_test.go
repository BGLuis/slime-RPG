package wolfrpg

import "testing"

// FuzzExtract corrompe arquivos do jogo: ler, traduzir e gravar podem devolver
// erro, mas não derrubar o processo. Rode com `ulimit -v` para que uma alocação
// exagerada apareça como falha.
func FuzzExtract(f *testing.F) {
	database := parityFile(f, "DataBase.dat")
	message := &WolfCommand{CID: CodeShowMessage, Args: []uint32{0}, StringArgs: []string{"こんにちは"},
		MoveData: &WolfMoveData{Unknown: make([]byte, 5), Route: []*WolfRouteCommand{{ID: 1, Args: []uint32{2}}}}}
	m, err := LoadWolfMap(mapWithCommands(message))
	if err != nil {
		f.Fatal(err)
	}
	m.Attributes = 0x66
	packedMap, err := m.Save()
	if err != nil {
		f.Fatal(err)
	}
	ce, err := LoadWolfCommonEvents(parityFile(f, "CommonEvent.dat"))
	if err != nil {
		f.Fatal(err)
	}
	ce.Magic[10] = 0x93

	for _, name := range []string{"CommonEvent.dat", "DataBase.dat", "DataBase.project", "Game.dat"} {
		f.Add(name, parityFile(f, name))
	}
	f.Add("CommonEvent.dat", ce.Save())
	f.Add("Map001.mps", mapWithCommands(message))
	f.Add("Map001.mps", packedMap)

	f.Fuzz(func(t *testing.T, name string, data []byte) {
		if name == "DataBase.project" {
			_, _ = LoadWolfDatabase(database, data)
			return
		}
		ext := NewExtractor()
		segs, err := ext.Extract(name, data, "ja")
		if err != nil {
			return
		}
		for i, s := range segs {
			segs[i] = s.WithTarget("PT<" + s.Source() + ">")
		}
		_, _ = ext.Inject(name, data, segs, "pt")
	})
}
