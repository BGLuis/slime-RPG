package unity

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/model"
	"github.com/BGLuis/slime-rpg/pkg/pipeline/masking"
)

func buildStringTableTypeTree(buf *bytes.Buffer) {
	type ttNode struct {
		lvl      uint8
		typ      string
		name     string
		byteSize int32
		meta     int32
	}
	nodes := []ttNode{
		{0, "MonoBehaviour", "Base", -1, 0x8000},
		{1, "PPtr<GameObject>", "m_GameObject", 12, 0x41},
		{2, "int", "m_FileID", 4, 0x41},
		{2, "SInt64", "m_PathID", 8, 0x41},
		{1, "UInt8", "m_Enabled", 1, 0x4101},
		{1, "PPtr<MonoScript>", "m_Script", 12, 0x0},
		{2, "int", "m_FileID", 4, 0x0},
		{2, "SInt64", "m_PathID", 8, 0x0},
		{1, "string", "m_Name", -1, 0x8000},
		{2, "Array", "Array", -1, 0x4001},
		{3, "int", "size", 4, 0x1},
		{3, "char", "data", 1, 0x1},
		{1, "LocaleIdentifier", "m_LocaleId", -1, 0x8000},
		{2, "string", "m_Code", -1, 0x8000},
		{3, "Array", "Array", -1, 0x4001},
		{4, "int", "size", 4, 0x1},
		{4, "char", "data", 1, 0x1},
		{1, "PPtr<$SharedTableData>", "m_SharedData", 12, 0x1},
		{2, "int", "m_FileID", 4, 0x1},
		{2, "SInt64", "m_PathID", 8, 0x1},
		{1, "MetadataCollection", "m_Metadata", -1, 0x0},
		{2, "IMetadata", "m_Items", -1, 0x0},
		{3, "Array", "Array", -1, 0x0},
		{4, "int", "size", 4, 0x0},
		{4, "managedRefArrayItem", "data", 8, 0x0},
		{5, "SInt64", "rid", 8, 0x0},
		{1, "TableEntryData", "m_TableData", -1, 0x8000},
		{2, "Array", "Array", -1, 0x8000},
		{3, "int", "size", 4, 0x0},
		{3, "TableEntryData", "data", -1, 0x8000},
		{4, "SInt64", "m_Id", 8, 0x0},
		{4, "string", "m_Localized", -1, 0x8000},
		{5, "Array", "Array", -1, 0x4001},
		{6, "int", "size", 4, 0x1},
		{6, "char", "data", 1, 0x1},
		{4, "MetadataCollection", "m_Metadata", -1, 0x0},
		{5, "IMetadata", "m_Items", -1, 0x0},
		{6, "Array", "Array", -1, 0x0},
		{7, "int", "size", 4, 0x0},
		{7, "managedRefArrayItem", "data", 8, 0x0},
		{8, "SInt64", "rid", 8, 0x0},
	}

	var strBuf bytes.Buffer
	offsets := make(map[string]uint32)
	addStr := func(s string) uint32 {
		if off, ok := offsets[s]; ok {
			return off
		}
		off := uint32(strBuf.Len())
		offsets[s] = off
		strBuf.WriteString(s)
		strBuf.WriteByte(0)
		return off
	}
	typeOffsets := make([]uint32, len(nodes))
	nameOffsets := make([]uint32, len(nodes))
	for i, nd := range nodes {
		typeOffsets[i] = addStr(nd.typ)
		nameOffsets[i] = addStr(nd.name)
	}

	_ = binary.Write(buf, binary.LittleEndian, int32(len(nodes)))
	_ = binary.Write(buf, binary.LittleEndian, int32(strBuf.Len()))
	for i, nd := range nodes {
		_ = binary.Write(buf, binary.LittleEndian, uint16(1))
		buf.WriteByte(nd.lvl)
		buf.WriteByte(0)
		_ = binary.Write(buf, binary.LittleEndian, typeOffsets[i])
		_ = binary.Write(buf, binary.LittleEndian, nameOffsets[i])
		_ = binary.Write(buf, binary.LittleEndian, nd.byteSize)
		_ = binary.Write(buf, binary.LittleEndian, int32(i))
		_ = binary.Write(buf, binary.LittleEndian, nd.meta)
		_ = binary.Write(buf, binary.LittleEndian, uint64(0))
	}
	buf.Write(strBuf.Bytes())
	_ = binary.Write(buf, binary.LittleEndian, int32(0)) // typeDependencies count
}

func buildSyntheticStringTableBundle(t testing.TB, tableName, localeCode string, entries []stringTableEntry, trailing []byte) []byte {
	t.Helper()
	st := &parsedStringTable{
		prefixRaw:     make([]byte, 28),
		name:          tableName,
		localeCode:    localeCode,
		sharedDataRaw: []byte{1, 0, 0, 0, 99, 0, 0, 0, 0, 0, 0, 0},
		tableMetaRIDs: []int64{7},
		entries:       entries,
		trailingRaw:   trailing,
	}
	stPayload := st.marshal(true)
	assetBundlePayload := []byte("ASSETBUNDLE_KEEP_ME")

	var meta bytes.Buffer
	_ = binary.Write(&meta, binary.BigEndian, uint32(0))
	_ = binary.Write(&meta, binary.BigEndian, uint32(0))
	_ = binary.Write(&meta, binary.BigEndian, uint32(22))
	_ = binary.Write(&meta, binary.BigEndian, uint32(0))
	meta.WriteByte(0)
	meta.Write([]byte{0, 0, 0})
	_ = binary.Write(&meta, binary.BigEndian, uint32(0))
	_ = binary.Write(&meta, binary.BigEndian, int64(0))
	_ = binary.Write(&meta, binary.BigEndian, int64(0))
	_ = binary.Write(&meta, binary.BigEndian, int64(0))

	meta.WriteString("6000.2.7f2")
	meta.WriteByte(0)
	_ = binary.Write(&meta, binary.LittleEndian, int32(19))
	meta.WriteByte(1) // EnableTypeTree = true

	_ = binary.Write(&meta, binary.LittleEndian, int32(2))
	// Type 0: MonoBehaviour StringTable
	_ = binary.Write(&meta, binary.LittleEndian, int32(114))
	meta.WriteByte(0)
	_ = binary.Write(&meta, binary.LittleEndian, int16(0))
	meta.Write(make([]byte, 16))
	meta.Write(make([]byte, 16))
	buildStringTableTypeTree(&meta)
	// Type 1: AssetBundle (142) without nodes
	_ = binary.Write(&meta, binary.LittleEndian, int32(142))
	meta.WriteByte(0)
	_ = binary.Write(&meta, binary.LittleEndian, int16(-1))
	meta.Write(make([]byte, 16))
	_ = binary.Write(&meta, binary.LittleEndian, int32(0)) // nodeCount
	_ = binary.Write(&meta, binary.LittleEndian, int32(0)) // strBufSize
	_ = binary.Write(&meta, binary.LittleEndian, int32(0)) // typeDeps

	// Objects: 2
	_ = binary.Write(&meta, binary.LittleEndian, int32(2))
	padTo(&meta, 4)
	_ = binary.Write(&meta, binary.LittleEndian, int64(500))
	_ = binary.Write(&meta, binary.LittleEndian, int64(0))
	_ = binary.Write(&meta, binary.LittleEndian, uint32(len(stPayload)))
	_ = binary.Write(&meta, binary.LittleEndian, int32(0))

	padTo(&meta, 4)
	obj2Start := int64((len(stPayload) + 15) &^ 15)
	_ = binary.Write(&meta, binary.LittleEndian, int64(1))
	_ = binary.Write(&meta, binary.LittleEndian, obj2Start)
	_ = binary.Write(&meta, binary.LittleEndian, uint32(len(assetBundlePayload)))
	_ = binary.Write(&meta, binary.LittleEndian, int32(1))

	_ = binary.Write(&meta, binary.LittleEndian, int32(0)) // scriptCount
	_ = binary.Write(&meta, binary.LittleEndian, int32(0)) // extCount
	padTo(&meta, 16)
	dataOffset := int64(meta.Len())

	var data bytes.Buffer
	data.Write(stPayload)
	padTo(&data, 16)
	data.Write(assetBundlePayload)

	sfRaw := append(meta.Bytes(), data.Bytes()...)
	binary.BigEndian.PutUint32(sfRaw[20:24], uint32(dataOffset-48))
	binary.BigEndian.PutUint64(sfRaw[24:32], uint64(len(sfRaw)))
	binary.BigEndian.PutUint64(sfRaw[32:40], uint64(dataOffset))

	packed, err := WriteUnityFS(&UnityFSArchive{
		FormatVersion: 8,
		VersionPlayer: "5.x.x",
		VersionEngine: "6000.2.7f2",
		Flags:         0x243,
		Entries: []UnityFSEntry{
			{Path: "CAB-test", Flags: 4, Data: sfRaw},
		},
	})
	if err != nil {
		t.Fatalf("WriteUnityFS failed: %v", err)
	}
	return packed
}

func TestLocalizationExtractorRoundTrip(t *testing.T) {
	trailing := []byte{2, 0, 0, 0, 1, 0, 0, 0, 42, 0, 0, 0, 0, 0, 0, 0, 'S', 'M', 'A', 'R', 'T'}
	entries := []stringTableEntry{
		{id: 10, localized: `Name: <style="iKey">{ProtagonistName}</style>`, metaRIDs: []int64{1}},
		{id: 20, localized: `Timer: {3:00}:{4:00} and <link=Key_Test>link</link>`, metaRIDs: nil},
		{id: 30, localized: `   `, metaRIDs: nil},
	}
	bundle := buildSyntheticStringTableBundle(t, "UI_en", "en", entries, trailing)

	if !IsLocalizationBundle(bundle) {
		t.Fatal("IsLocalizationBundle returned false")
	}

	ext := NewLocalizationExtractor()
	segs, err := ext.Extract("localization-string-tables-english_assets_all.bundle", bundle, "en")
	if err != nil {
		t.Fatalf("Extract failed: %v", err)
	}
	if len(segs) != 2 {
		t.Fatalf("expected 2 non-empty segments, got %d", len(segs))
	}
	if segs[0].Kind() != model.KindMenu {
		t.Fatalf("expected KindMenu for UI_en, got %s", segs[0].Kind())
	}

	segs[0] = segs[0].WithTarget(`Nome: <style="iKey">{ProtagonistName}</style> — Atenção`)
	segs[1] = segs[1].WithTarget(`Tempo: {3:00}:{4:00} e <link=Key_Test>ação</link>`)

	injected, err := ext.Inject("localization-string-tables-english_assets_all.bundle", bundle, segs, "pt")
	if err != nil {
		t.Fatalf("Inject failed: %v", err)
	}

	// Verifica re-extração e preservação de ManagedReferencesRegistry + AssetBundle.
	reSegs, err := ext.Extract("localization-string-tables-english_assets_all.bundle", injected, "pt")
	if err != nil {
		t.Fatalf("re-Extract failed: %v", err)
	}
	if len(reSegs) != 2 || reSegs[0].Source() != segs[0].Target() || reSegs[1].Source() != segs[1].Target() {
		t.Fatalf("unexpected re-extracted segments: %+v", reSegs)
	}

	arch, err := ReadUnityFSArchive(injected)
	if err != nil {
		t.Fatalf("ReadUnityFSArchive failed: %v", err)
	}
	sf, err := ParseSerializedFile(arch.Entries[0].Path, arch.Entries[0].Data)
	if err != nil {
		t.Fatalf("ParseSerializedFile failed: %v", err)
	}
	abRaw, err := sf.ObjectByPathID[1].RawBytes()
	if err != nil || string(abRaw) != "ASSETBUNDLE_KEEP_ME" {
		t.Fatalf("AssetBundle object was corrupted: %q (%v)", string(abRaw), err)
	}
	stRaw, err := sf.ObjectByPathID[500].RawBytes()
	if err != nil {
		t.Fatalf("read StringTable failed: %v", err)
	}
	parsedST, err := parseStringTable(stRaw, sf.LittleEndian)
	if err != nil {
		t.Fatalf("parseStringTable failed: %v", err)
	}
	if !bytes.Equal(parsedST.trailingRaw, trailing) {
		t.Fatalf("trailing ManagedReferencesRegistry mismatch: got %v want %v", parsedST.trailingRaw, trailing)
	}
	if len(parsedST.entries) != 3 || parsedST.entries[2].localized != "   " {
		t.Fatalf("blank entry was altered: %+v", parsedST.entries)
	}
}

func TestLocalizationMaskMatchers(t *testing.T) {
	m := masking.NewMaskerWith(LocalizationMaskMatchers()...)
	samples := []string{
		`Name: <style="iKey">{ProtagonistName}</style>`,
		`Check <link=Key_YardShroom_desc>'God of Diarrhea'</link> at {3:00}:{4:00}`,
		`<color=#FF00AA><b>Alert</b></color>: {ItemCount} items (%d)`,
	}
	for _, s := range samples {
		masked, tokens := m.Mask(s)
		if strings.ContainsAny(masked, "<>{}") {
			t.Fatalf("unmasked tag or placeholder in %q -> %q", s, masked)
		}
		got, err := m.Unmask(masked, tokens)
		if err != nil || got != s {
			t.Fatalf("roundtrip failed for %q: got %q err=%v", s, got, err)
		}
	}
}

func TestSelectLocalizationBundleAndIsLocalizationGame(t *testing.T) {
	root := t.TempDir()
	aaDir := filepath.Join(root, "TestGame_Data", "StreamingAssets", "aa", "StandaloneWindows64")
	if err := os.MkdirAll(aaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	enBundle := buildSyntheticStringTableBundle(t, "UI_en", "en", []stringTableEntry{{id: 1, localized: "Start"}}, nil)
	jaBundle := buildSyntheticStringTableBundle(t, "UI_ja", "ja", []stringTableEntry{{id: 1, localized: "開始"}}, nil)

	enPath := filepath.Join(aaDir, "localization-string-tables-english_assets_all.bundle")
	jaPath := filepath.Join(aaDir, "localization-string-tables-日本語_assets_all.bundle")
	if err := os.WriteFile(enPath, enBundle, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jaPath, jaBundle, 0o644); err != nil {
		t.Fatal(err)
	}

	dataDir, bundles, ok := IsLocalizationGame(root)
	if !ok || len(bundles) != 2 || filepath.Base(dataDir) != "TestGame_Data" {
		t.Fatalf("IsLocalizationGame failed: ok=%v dataDir=%q bundles=%v", ok, dataDir, bundles)
	}

	if got, err := SelectLocalizationBundle(bundles, "", ""); err != nil || got != enPath {
		t.Fatalf("default selection = %q, %v; want %q", got, err, enPath)
	}
	if got, err := SelectLocalizationBundle(bundles, "ja", ""); err != nil || got != jaPath {
		t.Fatalf("srcLang=ja selection = %q, %v; want %q", got, err, jaPath)
	}
	if got, err := SelectLocalizationBundle(bundles, "en", "日本語"); err != nil || got != jaPath {
		t.Fatalf("localeOpt=日本語 selection = %q, %v; want %q", got, err, jaPath)
	}
	if _, err := SelectLocalizationBundle(bundles, "en", "klingon"); err == nil {
		t.Fatal("expected error for unknown unity.locale")
	}
}

// SLIME_LOCALIZATION_GAME aponta para a pasta de um Peeping Office Worker real; sem ela o teste é ignorado.
func TestRealPeepingOfficeWorkerRoundTrip(t *testing.T) {
	gameDir := os.Getenv("SLIME_LOCALIZATION_GAME")
	if gameDir == "" {
		t.Skip("defina SLIME_LOCALIZATION_GAME")
	}

	dataDir, bundles, ok := IsLocalizationGame(gameDir)
	if !ok || len(bundles) != 5 {
		t.Fatalf("IsLocalizationGame = (%q, %d bundles, %v)", dataDir, len(bundles), ok)
	}

	enBundle, err := SelectLocalizationBundle(bundles, "en", "")
	if err != nil {
		t.Fatalf("SelectLocalizationBundle(en) failed: %v", err)
	}
	enRaw, err := os.ReadFile(enBundle)
	if err != nil {
		t.Fatal(err)
	}

	ext := NewLocalizationExtractor()
	segs, err := ext.Extract(filepath.Base(enBundle), enRaw, "en")
	if err != nil {
		t.Fatalf("Extract(en) failed: %v", err)
	}
	if len(segs) < 7000 {
		t.Fatalf("expected at least 7000 non-empty segments in english bundle, got %d", len(segs))
	}

	masker := masking.NewMaskerWith(LocalizationMaskMatchers()...)
	translatedSegs := make([]*model.Segment, len(segs))
	for i, s := range segs {
		masked, tokens := masker.Mask(s.Source())
		unmasked, err := masker.Unmask("[PT-BR: áéíóúãõçâêô] "+masked, tokens)
		if err != nil {
			t.Fatalf("mask/unmask failed on %s (%q): %v", s.ID(), s.Source(), err)
		}
		translatedSegs[i] = s.WithTarget(unmasked)
	}

	outBundle, err := ext.Inject(filepath.Base(enBundle), enRaw, translatedSegs, "pt")
	if err != nil {
		t.Fatalf("Inject(en) failed: %v", err)
	}

	reSegs, err := ext.Extract(filepath.Base(enBundle), outBundle, "pt")
	if err != nil {
		t.Fatalf("re-Extract(en) failed: %v", err)
	}
	if len(reSegs) != len(segs) {
		t.Fatalf("re-extracted count mismatch: %d vs %d", len(reSegs), len(segs))
	}
	for i := range reSegs {
		if reSegs[i].Source() != translatedSegs[i].Target() {
			t.Fatalf("segment %s mismatch after roundtrip", reSegs[i].ID())
		}
	}

	// Confirma preservação do AssetBundle (ClassID 142) e contagem de tabelas.
	origArch, err := ReadUnityFSArchive(enRaw)
	if err != nil {
		t.Fatal(err)
	}
	newArch, err := ReadUnityFSArchive(outBundle)
	if err != nil {
		t.Fatal(err)
	}
	origSF, err := ParseSerializedFile(origArch.Entries[0].Path, origArch.Entries[0].Data)
	if err != nil {
		t.Fatal(err)
	}
	newSF, err := ParseSerializedFile(newArch.Entries[0].Path, newArch.Entries[0].Data)
	if err != nil {
		t.Fatal(err)
	}
	if len(origSF.Objects) != len(newSF.Objects) {
		t.Fatalf("object count changed: %d vs %d", len(newSF.Objects), len(origSF.Objects))
	}
	origAB, _ := origSF.ObjectByPathID[1].RawBytes()
	newAB, _ := newSF.ObjectByPathID[1].RawBytes()
	if !bytes.Equal(origAB, newAB) {
		t.Fatalf("AssetBundle object (PathID 1) changed")
	}

	// Verifica preservação byte-a-byte de ManagedReferencesRegistry no bundle 繁體中文.
	twBundle, err := SelectLocalizationBundle(bundles, "", "zh-TW")
	if err != nil {
		t.Fatal(err)
	}
	twRaw, err := os.ReadFile(twBundle)
	if err != nil {
		t.Fatal(err)
	}
	twSegs, err := ext.Extract(filepath.Base(twBundle), twRaw, "zh-TW")
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range twSegs {
		twSegs[i] = s.WithTarget("PT:" + s.Source())
	}
	twOut, err := ext.Inject(filepath.Base(twBundle), twRaw, twSegs, "pt")
	if err != nil {
		t.Fatalf("Inject(zh-TW) failed: %v", err)
	}
	twOrigArch, _ := ReadUnityFSArchive(twRaw)
	twNewArch, _ := ReadUnityFSArchive(twOut)
	twOrigSF, _ := ParseSerializedFile(twOrigArch.Entries[0].Path, twOrigArch.Entries[0].Data)
	twNewSF, _ := ParseSerializedFile(twNewArch.Entries[0].Path, twNewArch.Entries[0].Data)
	for _, o := range twOrigSF.Objects {
		if o.ClassID != classIDMonoBehaviour || !isStringTableType(typeNodeForObject(twOrigSF, o)) {
			continue
		}
		b1, _ := o.RawBytes()
		b2, _ := twNewSF.ObjectByPathID[o.PathID].RawBytes()
		st1, err := parseStringTable(b1, twOrigSF.LittleEndian)
		if err != nil {
			t.Fatal(err)
		}
		st2, err := parseStringTable(b2, twNewSF.LittleEndian)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(st1.trailingRaw, st2.trailingRaw) {
			t.Fatalf("zh-TW table %s trailing ManagedReferencesRegistry mismatch (%d vs %d)", st1.name, len(st1.trailingRaw), len(st2.trailingRaw))
		}
	}
}
