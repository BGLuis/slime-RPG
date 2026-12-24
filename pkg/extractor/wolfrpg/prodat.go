package wolfrpg

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"math/bits"

	"github.com/BGLuis/slime-rpg/pkg/extractor/wolfrpg/dxa"
)

// Proteção dos arquivos de dados do editor Pro 3.5: um cabeçalho de 143 bytes
// (15 de controle e 128 do hash da senha do projeto) no lugar da assinatura do
// arquivo, um XOR sobre o arquivo inteiro e uma cifra AES sobre o início dele.
// Nenhuma das camadas depende da senha.
//
// Porte do UberWolf (https://github.com/Sinflower/UberWolf, Copyright (c)
// Sinflower, licença MIT).

const (
	proHeaderSize = 143
	proMaskStart  = 10
	proAESStart   = 20
)

// proKind descreve um tipo de arquivo protegido: o sal fixo da chave AES, a
// assinatura que o cabeçalho substitui e os bytes dele que semeiam o XOR.
type proKind struct {
	salt  string
	magic []byte
	seed  [3]int
}

var (
	proGameDat     = proKind{"basicD1", []byte("\x00W\x00\x00OL\x00FMU"), [3]int{0, 8, 6}}
	proCommonEvent = proKind{"Commo2", []byte("\x00W\x00\x00OLUFC\x00"), [3]int{0, 3, 9}}
	proDatabase    = proKind{"DBase4", []byte("\x00W\x00\x00OLUFM\x00"), [3]int{0, 3, 9}}
)

func isProV3(data []byte) bool {
	return len(data) >= proHeaderSize && data[1] == 0x50 && data[5] >= 0x57
}

// proMask aplica o XOR do arquivo inteiro. Os bytes que o semeiam ficam antes
// do trecho mascarado, então a mesma chamada cifra e decifra.
func proMask(data []byte, seed [3]int) {
	state := uint32(0xB)<<24 | uint32(data[seed[0]])<<16 | uint32(data[seed[1]])<<8 | uint32(data[seed[2]])
	state ^= state << 11
	state ^= state >> 19
	state ^= state << 7
	rn := int32(state)
	for i := proMaskStart; i < len(data); i++ {
		v := (((rn << 15) ^ rn) >> 21) ^ (rn << 15) ^ rn
		rn = (v << 9) ^ v
		data[i] ^= byte(rn % 0xF9)
	}
}

// proCipher aplica a cifra AES ao início de data, que já passou por proMask.
// Chave, IV e tamanho do trecho saem de bytes do cabeçalho que a cifra não
// alcança, então a mesma chamada cifra e decifra.
func proCipher(data []byte, salt string) {
	rng := NewMSVCRandom(uint32(data[12]))
	size := len(data) - proAESStart
	if size >= int(rng.Rand(randMax)%126+200) {
		size = min(size, int(rng.Rand(randMax)%126+200))
	}

	d0, d1, d2 := data[7], data[11], data[13]
	dyn := []byte{byte((int(d0) + 2*int(d1)) % 0xF6), d2 ^ data[14], d0 ^ data[12], d0 + d2 - d1}
	for i, b := range dyn {
		if b == 0 {
			dyn[i] = 1
		}
	}
	digest := hex.EncodeToString(proHash(append(dyn, salt...)))
	var key, iv [16]byte
	copy(key[:], digest[12:])
	copy(iv[:], digest[73:])
	dxa.AESCTR(key, iv, data[proAESStart:proAESStart+size])
}

// proProject decifra (ou cifra) o .project de um banco de dados protegido.
func proProject(data []byte) []byte {
	out := bytes.Clone(data)
	rng := NewMSVCRandom(0)
	for i := range out {
		out[i] ^= byte(rng.Rand(randMax))
	}
	return out
}

// proUnprotect devolve o arquivo como o editor comum o gravaria e o cabeçalho
// de proteção, que proProtect precisa para regravar.
func proUnprotect(data []byte, kind proKind) (plain, header []byte) {
	buf := bytes.Clone(data)
	proMask(buf, kind.seed)
	proCipher(buf, kind.salt)
	return append(bytes.Clone(kind.magic), buf[proHeaderSize:]...), buf[:proHeaderSize]
}

// proProtect refaz a proteção de plain com o cabeçalho devolvido por proUnprotect.
func proProtect(plain, header []byte, kind proKind) []byte {
	buf := append(bytes.Clone(header), plain[len(kind.magic):]...)
	proCipher(buf, kind.salt)
	proMask(buf, kind.seed)
	return buf
}

var proHashInit = [8]uint64{
	0x123456789ABCDEF0, 0xFEDCBA9876543210, 0x0F1E2D3C4B5A6978, 0x89ABCDEF01234567,
	0x13579BDF02468ACE, 0xF0E1D2C3B4A59687, 0x5A6B7C8D9E0F1A2B, 0x1A2B3C4D5E6F7890,
}

var sha512K = [80]uint64{
	0x428a2f98d728ae22, 0x7137449123ef65cd, 0xb5c0fbcfec4d3b2f, 0xe9b5dba58189dbbc,
	0x3956c25bf348b538, 0x59f111f1b605d019, 0x923f82a4af194f9b, 0xab1c5ed5da6d8118,
	0xd807aa98a3030242, 0x12835b0145706fbe, 0x243185be4ee4b28c, 0x550c7dc3d5ffb4e2,
	0x72be5d74f27b896f, 0x80deb1fe3b1696b1, 0x9bdc06a725c71235, 0xc19bf174cf692694,
	0xe49b69c19ef14ad2, 0xefbe4786384f25e3, 0x0fc19dc68b8cd5b5, 0x240ca1cc77ac9c65,
	0x2de92c6f592b0275, 0x4a7484aa6ea6e483, 0x5cb0a9dcbd41fbd4, 0x76f988da831153b5,
	0x983e5152ee66dfab, 0xa831c66d2db43210, 0xb00327c898fb213f, 0xbf597fc7beef0ee4,
	0xc6e00bf33da88fc2, 0xd5a79147930aa725, 0x06ca6351e003826f, 0x142929670a0e6e70,
	0x27b70a8546d22ffc, 0x2e1b21385c26c926, 0x4d2c6dfc5ac42aed, 0x53380d139d95b3df,
	0x650a73548baf63de, 0x766a0abb3c77b2a8, 0x81c2c92e47edaee6, 0x92722c851482353b,
	0xa2bfe8a14cf10364, 0xa81a664bbc423001, 0xc24b8b70d0f89791, 0xc76c51a30654be30,
	0xd192e819d6ef5218, 0xd69906245565a910, 0xf40e35855771202a, 0x106aa07032bbd1b8,
	0x19a4c116b8d2d0c8, 0x1e376c085141ab53, 0x2748774cdf8eeb99, 0x34b0bcb5e19b48a8,
	0x391c0cb3c5c95a63, 0x4ed8aa4ae3418acb, 0x5b9cca4f7763e373, 0x682e6ff3d6b2b8a3,
	0x748f82ee5defb2fc, 0x78a5636f43172f60, 0x84c87814a1f0ab72, 0x8cc702081a6439ec,
	0x90befffa23631e28, 0xa4506cebde82bde9, 0xbef9a3f7b2c67915, 0xc67178f2e372532b,
	0xca273eceea26619c, 0xd186b8c721c0c207, 0xeada7dd6cde0eb1e, 0xf57d4f7fee6ed178,
	0x06f067aa72176fba, 0x0a637dc5a2c898a6, 0x113f9804bef90dae, 0x1b710b35131c471b,
	0x28db77f523047d84, 0x32caab7b40c72493, 0x3c9ebe0a15c9bebc, 0x431d67c49c100d4c,
	0x4cc5d4becb3e42b6, 0x597f299cfc657e2a, 0x5fcb6fab3ad6faec, 0x6c44198c4a475817,
}

// proHash é o SHA-512 com as alterações do editor Pro: valores iniciais
// próprios, um termo a mais em cada rodada e um XOR ao somar o bloco.
func proHash(msg []byte) []byte {
	padded := append(bytes.Clone(msg), 0x80)
	for len(padded)%128 != 112 {
		padded = append(padded, 0)
	}
	padded = binary.BigEndian.AppendUint64(padded, 0)
	padded = binary.BigEndian.AppendUint64(padded, uint64(len(msg))*8)

	h := proHashInit
	for ; len(padded) > 0; padded = padded[128:] {
		var w [80]uint64
		for i := 0; i < 16; i++ {
			w[i] = binary.BigEndian.Uint64(padded[i*8:])
		}
		for i := 16; i < 80; i++ {
			s0 := bits.RotateLeft64(w[i-15], -1) ^ bits.RotateLeft64(w[i-15], -8) ^ w[i-15]>>7
			s1 := bits.RotateLeft64(w[i-2], -19) ^ bits.RotateLeft64(w[i-2], -61) ^ w[i-2]>>6
			w[i] = w[i-16] + s0 + w[i-7] + s1
		}
		s := h
		for i := 0; i < 80; i++ {
			big1 := bits.RotateLeft64(s[4], -14) ^ bits.RotateLeft64(s[4], -18) ^ bits.RotateLeft64(s[4], -41)
			big0 := bits.RotateLeft64(s[0], -28) ^ bits.RotateLeft64(s[0], -34) ^ bits.RotateLeft64(s[0], -39)
			ch := s[4]&s[5] ^ ^s[4]&s[6]
			maj := s[0]&s[1] ^ s[0]&s[2] ^ s[1]&s[2]
			t1 := s[7] + big1 + (s[4]>>3 ^ ch) + sha512K[i] + w[i]
			t2 := big0 + maj
			s = [8]uint64{t1 + t2, s[0], s[1], s[2], s[3] + t1, s[4], s[5], s[6]}
		}
		for i := range h {
			h[i] += s[i] ^ 0x123456789ABCDEF0
		}
	}
	out := make([]byte, 0, 64)
	for _, v := range h {
		out = binary.BigEndian.AppendUint64(out, v)
	}
	return out
}
