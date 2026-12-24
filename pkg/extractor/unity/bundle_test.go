package unity

import (
	"bytes"
	"crypto/sha256"
	"testing"
)

func TestWriteAndReadUnityFSRoundTrip(t *testing.T) {
	// Payload maior que 128 KiB (compressível) + payload incompressível + entrada .resS
	big := bytes.Repeat([]byte("UnityLocalizationStringTablePayload-1234567890-"), 5000)

	incompressible := make([]byte, 4096)
	seed := sha256.Sum256([]byte("seed"))
	for off := 0; off < len(incompressible); off += len(seed) {
		seed = sha256.Sum256(seed[:])
		copy(incompressible[off:], seed[:])
	}

	arch := &UnityFSArchive{
		FormatVersion: 8,
		VersionPlayer: "5.x.x",
		VersionEngine: "6000.2.7f2",
		Flags:         0x243,
		Entries: []UnityFSEntry{
			{Path: "CAB-main", Flags: 4, Data: big},
			{Path: "CAB-main.resS", Flags: 0, Data: incompressible},
		},
	}

	packed, err := WriteUnityFS(arch)
	if err != nil {
		t.Fatalf("WriteUnityFS failed: %v", err)
	}

	gotArch, err := ReadUnityFSArchive(packed)
	if err != nil {
		t.Fatalf("ReadUnityFSArchive failed: %v", err)
	}
	if gotArch.FormatVersion != 8 || gotArch.VersionEngine != "6000.2.7f2" {
		t.Fatalf("unexpected header: %+v", gotArch)
	}
	if len(gotArch.Entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(gotArch.Entries))
	}
	if !bytes.Equal(gotArch.Entries[0].Data, big) {
		t.Fatalf("entry 0 data mismatch (len=%d vs %d)", len(gotArch.Entries[0].Data), len(big))
	}
	if !bytes.Equal(gotArch.Entries[1].Data, incompressible) {
		t.Fatalf("entry 1 (.resS) data mismatch")
	}

	// ReadUnityFS deve continuar filtrando .resS/.resource.
	sfEntries, err := ReadUnityFS(packed)
	if err != nil {
		t.Fatalf("ReadUnityFS failed: %v", err)
	}
	if len(sfEntries) != 1 || sfEntries[0].Path != "CAB-main" || !bytes.Equal(sfEntries[0].Data, big) {
		t.Fatalf("unexpected ReadUnityFS result: %d entries", len(sfEntries))
	}
}
