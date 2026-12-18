package unity

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func buildSyntheticSerializedFileV22(t *testing.T, obj1, obj2 []byte) []byte {
	t.Helper()
	var meta bytes.Buffer
	// Header v22 (48 bytes)
	_ = binary.Write(&meta, binary.BigEndian, uint32(0))  // metaSize32
	_ = binary.Write(&meta, binary.BigEndian, uint32(0))  // fileSize32
	_ = binary.Write(&meta, binary.BigEndian, uint32(22)) // version
	_ = binary.Write(&meta, binary.BigEndian, uint32(0))  // dataOffset32
	meta.WriteByte(0)                                     // bigEndian = false (LE)
	meta.Write([]byte{0, 0, 0})                           // pad
	_ = binary.Write(&meta, binary.BigEndian, uint32(0))  // metaSize64 (placeholder)
	_ = binary.Write(&meta, binary.BigEndian, int64(0))   // fileSize64 (placeholder at 24..32)
	_ = binary.Write(&meta, binary.BigEndian, int64(0))   // dataOffset64 (placeholder at 32..40)
	_ = binary.Write(&meta, binary.BigEndian, int64(0))   // unknown

	meta.WriteString("6000.2.7f2")
	meta.WriteByte(0)
	_ = binary.Write(&meta, binary.LittleEndian, int32(19)) // targetPlatform (StandaloneWindows64)
	meta.WriteByte(0)                                       // EnableTypeTree = false

	// Types: 2 types (ClassID 114, ClassID 142)
	_ = binary.Write(&meta, binary.LittleEndian, int32(2))
	// Type 0: MonoBehaviour (114)
	_ = binary.Write(&meta, binary.LittleEndian, int32(114))
	meta.WriteByte(0)                                      // IsStripped
	_ = binary.Write(&meta, binary.LittleEndian, int16(0)) // ScriptTypeIndex
	meta.Write(make([]byte, 16))                           // script_id
	meta.Write(make([]byte, 16))                           // old_type_hash
	// Type 1: AssetBundle (142)
	_ = binary.Write(&meta, binary.LittleEndian, int32(142))
	meta.WriteByte(0)                                       // IsStripped
	_ = binary.Write(&meta, binary.LittleEndian, int16(-1)) // ScriptTypeIndex
	meta.Write(make([]byte, 16))                            // old_type_hash

	// Objects: 2
	_ = binary.Write(&meta, binary.LittleEndian, int32(2))
	padTo(&meta, 4)
	// Object 1 at relStart=0
	_ = binary.Write(&meta, binary.LittleEndian, int64(101))
	_ = binary.Write(&meta, binary.LittleEndian, int64(0))
	_ = binary.Write(&meta, binary.LittleEndian, uint32(len(obj1)))
	_ = binary.Write(&meta, binary.LittleEndian, int32(0))

	padTo(&meta, 4)
	obj2Start := int64((len(obj1) + 15) &^ 15)
	_ = binary.Write(&meta, binary.LittleEndian, int64(1))
	_ = binary.Write(&meta, binary.LittleEndian, obj2Start)
	_ = binary.Write(&meta, binary.LittleEndian, uint32(len(obj2)))
	_ = binary.Write(&meta, binary.LittleEndian, int32(1))

	// ScriptTypes (0), Externals (0)
	_ = binary.Write(&meta, binary.LittleEndian, int32(0))
	_ = binary.Write(&meta, binary.LittleEndian, int32(0))

	padTo(&meta, 16)
	dataOffset := int64(meta.Len())

	var data bytes.Buffer
	data.Write(obj1)
	padTo(&data, 16)
	data.Write(obj2)

	raw := append(meta.Bytes(), data.Bytes()...)
	binary.BigEndian.PutUint32(raw[20:24], uint32(dataOffset-48))
	binary.BigEndian.PutUint64(raw[24:32], uint64(len(raw)))
	binary.BigEndian.PutUint64(raw[32:40], uint64(dataOffset))
	return raw
}

func TestSerializedFileRebuild(t *testing.T) {
	orig1 := []byte("original-short-payload")
	orig2 := []byte("assetbundle-untouched-object-12345")
	raw := buildSyntheticSerializedFileV22(t, orig1, orig2)

	sf, err := ParseSerializedFile("CAB-test", raw)
	if err != nil {
		t.Fatalf("ParseSerializedFile failed: %v", err)
	}

	// 1. Rebuild sem alterações deve preservar payloads
	same, err := sf.Rebuild(nil)
	if err != nil {
		t.Fatalf("Rebuild(nil) failed: %v", err)
	}
	sfSame, err := ParseSerializedFile("CAB-test", same)
	if err != nil {
		t.Fatalf("ParseSerializedFile(same) failed: %v", err)
	}
	if b1, _ := sfSame.ObjectByPathID[101].RawBytes(); !bytes.Equal(b1, orig1) {
		t.Fatalf("obj 101 mismatch after empty rebuild")
	}
	if b2, _ := sfSame.ObjectByPathID[1].RawBytes(); !bytes.Equal(b2, orig2) {
		t.Fatalf("obj 1 mismatch after empty rebuild")
	}

	// 2. Rebuild aumentando e depois reduzindo obj 101
	bigger := bytes.Repeat([]byte("PT-BR-TRADUCAO-"), 20)
	rebuilt, err := sf.Rebuild(map[int64][]byte{101: bigger})
	if err != nil {
		t.Fatalf("Rebuild(bigger) failed: %v", err)
	}
	sfBig, err := ParseSerializedFile("CAB-test", rebuilt)
	if err != nil {
		t.Fatalf("ParseSerializedFile(rebuilt) failed: %v", err)
	}
	o1 := sfBig.ObjectByPathID[101]
	o2 := sfBig.ObjectByPathID[1]
	if o2 == nil || (o2.ByteStart-sfBig.DataOffset)%16 != 0 {
		t.Fatalf("expected 16-byte alignment for second object, ByteStart=%d DataOffset=%d", o2.ByteStart, sfBig.DataOffset)
	}
	if b1, _ := o1.RawBytes(); !bytes.Equal(b1, bigger) {
		t.Fatalf("obj 101 payload mismatch after bigger rebuild")
	}
	if b2, _ := o2.RawBytes(); !bytes.Equal(b2, orig2) {
		t.Fatalf("obj 1 (untouched) mismatch after bigger rebuild")
	}

	smaller := []byte("ok")
	rebuiltSmall, err := sfBig.Rebuild(map[int64][]byte{101: smaller})
	if err != nil {
		t.Fatalf("Rebuild(smaller) failed: %v", err)
	}
	sfSmall, err := ParseSerializedFile("CAB-test", rebuiltSmall)
	if err != nil {
		t.Fatalf("ParseSerializedFile(small) failed: %v", err)
	}
	if b1, _ := sfSmall.ObjectByPathID[101].RawBytes(); !bytes.Equal(b1, smaller) {
		t.Fatalf("obj 101 payload mismatch after smaller rebuild")
	}
	if b2, _ := sfSmall.ObjectByPathID[1].RawBytes(); !bytes.Equal(b2, orig2) {
		t.Fatalf("obj 1 mismatch after smaller rebuild")
	}
}
