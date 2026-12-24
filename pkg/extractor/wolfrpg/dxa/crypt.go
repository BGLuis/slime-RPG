package dxa

import "encoding/binary"

// Criptografia das versões novas do Wolf RPG (Data.wolf do Wolf RPG Editor 3.31+):
// um XOR por posição, uma cifra de bloco AES-like em modo CTR sobre o início do
// arquivo e sobre as tabelas, e um segundo XOR por posição para os dados.
//
// As variantes do Wolf RPG 3.5 e do editor Pro seguem o UberWolf
// (https://github.com/Sinflower/UberWolf, Copyright (c) 2023 Sinflower, licença MIT).

// isV35 indica o esquema do Wolf RPG 3.5, comum ou Pro.
func isV35(version int) bool {
	return (version >= 0x15E && version < 0x3E8) || version >= 0x3FC
}

// winRand é o gerador congruencial linear da MSVCRT.
type winRand struct{ state uint32 }

func (r *winRand) next() int {
	r.state = r.state*214013 + 2531011
	return int(r.state>>16) & 0x7FFF
}

func rotr8(v byte, r uint) byte { return v>>(r%8) | v<<(8-r%8) }

var sbox = [256]byte{
	0x63, 0x7C, 0x77, 0x7B, 0xF2, 0x6B, 0x6F, 0xC5, 0x30, 0x01, 0x67, 0x2B, 0xFE, 0xD7, 0xAB, 0x76,
	0xCA, 0x82, 0xC9, 0x7D, 0xFA, 0x59, 0x47, 0xF0, 0xAD, 0xD4, 0xA2, 0xAF, 0x9C, 0xA4, 0x72, 0xC0,
	0xB7, 0xFD, 0x93, 0x26, 0x36, 0x3F, 0xF7, 0xCC, 0x34, 0xA5, 0xE5, 0xF1, 0x71, 0xD8, 0x31, 0x15,
	0x04, 0xC7, 0x23, 0xC3, 0x18, 0x96, 0x05, 0x9A, 0x07, 0x12, 0x80, 0xE2, 0xEB, 0x27, 0xB2, 0x75,
	0x09, 0x83, 0x2C, 0x1A, 0x1B, 0x6E, 0x5A, 0xA0, 0x52, 0x3B, 0xD6, 0xB3, 0x29, 0xE3, 0x2F, 0x84,
	0x53, 0xD1, 0x00, 0xED, 0x20, 0xFC, 0xB1, 0x5B, 0x6A, 0xCB, 0xBE, 0x39, 0x4A, 0x4C, 0x58, 0xCF,
	0xD0, 0xEF, 0xAA, 0xFB, 0x43, 0x4D, 0x33, 0x85, 0x45, 0xF9, 0x02, 0x7F, 0x50, 0x3C, 0x9F, 0xA8,
	0x51, 0xA3, 0x40, 0x8F, 0x92, 0x9D, 0x38, 0xF5, 0xBC, 0xB6, 0xDA, 0x21, 0x10, 0xFF, 0xF3, 0xD2,
	0xCD, 0x0C, 0x13, 0xEC, 0x5F, 0x97, 0x44, 0x17, 0xC4, 0xA7, 0x7E, 0x3D, 0x64, 0x5D, 0x19, 0x73,
	0x60, 0x81, 0x4F, 0xDC, 0x22, 0x2A, 0x90, 0x88, 0x46, 0xEE, 0xB8, 0x14, 0xDE, 0x5E, 0x0B, 0xDB,
	0xE0, 0x32, 0x3A, 0x0A, 0x49, 0x06, 0x24, 0x5C, 0xC2, 0xD3, 0xAC, 0x62, 0x91, 0x95, 0xE4, 0x79,
	0xE7, 0xC8, 0x37, 0x6D, 0x8D, 0xD5, 0x4E, 0xA9, 0x6C, 0x56, 0xF4, 0xEA, 0x65, 0x7A, 0xAE, 0x08,
	0xBA, 0x78, 0x25, 0x2E, 0x1C, 0xA6, 0xB4, 0xC6, 0xE8, 0xDD, 0x74, 0x1F, 0x4B, 0xBD, 0x8B, 0x8A,
	0x70, 0x3E, 0xB5, 0x66, 0x48, 0x03, 0xF6, 0x0E, 0x61, 0x35, 0x57, 0xB9, 0x86, 0xC1, 0x1D, 0x9E,
	0xE1, 0xF8, 0x98, 0x11, 0x69, 0xD9, 0x8E, 0x94, 0x9B, 0x1E, 0x87, 0xE9, 0xCE, 0x55, 0x28, 0xDF,
	0x8C, 0xA1, 0x89, 0x0D, 0xBF, 0xE6, 0x42, 0x68, 0x41, 0x99, 0x2D, 0x0F, 0xB0, 0x54, 0xBB, 0x16,
}

var rcon = [11]byte{0x8D, 0x01, 0x02, 0x04, 0x08, 0x10, 0x20, 0x40, 0x80, 0x1B, 0x36}

func xtime(x byte) byte { return x<<1 ^ (x>>7)*0x1B }

func aesKeyExpansion(key [16]byte) [176]byte {
	var rk [176]byte
	copy(rk[:16], key[:])
	for i := 4; i < 44; i++ {
		t := [4]byte{rk[(i-1)*4], rk[(i-1)*4+1], rk[(i-1)*4+2], rk[(i-1)*4+3]}
		if i%4 == 0 {
			t = [4]byte{t[1], t[2], t[3], t[0]}
			t[0] = sbox[t[0]] ^ rcon[i/4]
			t[1] = sbox[t[1]] >> 4
			t[2] = ^sbox[t[2]]
			t[3] = rotr8(sbox[t[3]], 7)
		}
		for j := 0; j < 4; j++ {
			rk[i*4+j] = rk[(i-4)*4+j] ^ t[j]
		}
	}
	return rk
}

func shiftRows(s *[16]byte) {
	s[1], s[5], s[9], s[13] = s[5], s[9], s[13], s[1]
	s[2], s[10] = s[10], s[2]
	s[6], s[14] = s[14], s[6]
	s[3], s[7], s[11], s[15] = s[15], s[3], s[7], s[11]
}

func aesCipher(s *[16]byte, rk *[176]byte) {
	for i := range s {
		s[i] ^= rk[i]
	}
	for r := 1; r < 10; r++ {
		for i := range s {
			s[i] = sbox[s[i]]
		}
		shiftRows(s)
		for c := 0; c < 16; c += 4 {
			s0, s1, s2, s3 := s[c], s[c+1], s[c+2], s[c+3]
			t := s0 ^ s1 ^ s2 ^ s3
			s[c] ^= t ^ xtime(s1^s0)
			s[c+1] ^= t ^ xtime(s2^s1)
			s[c+2] ^= t ^ xtime(s2^s3)
			s[c+3] ^= t ^ xtime(s3^s0)
		}
		for i := range s {
			s[i] ^= rk[r*16+i]
		}
	}
	for i := range s {
		s[i] = sbox[s[i]]
	}
	shiftRows(s)
	for i := range s {
		s[i] ^= rk[160+i]
	}
}

// aesCTR é o fluxo de chave em modo CTR. O contador persiste entre chamadas a
// xor: o Wolf cifra o início do arquivo e depois as tabelas com o mesmo fluxo.
type aesCTR struct {
	rk [176]byte
	iv [16]byte
}

// newAESCTR deriva chave e IV da senha do cabeçalho. proKey são os 4 bytes da
// chave do editor Pro (nil fora dele).
func newAESCTR(pwd, proKey []byte, version int) *aesCTR {
	var pro [4]byte
	copy(pro[:], proKey)
	var key, iv [16]byte
	for i := 0; i < 15; i++ {
		switch {
		case isV35(version):
			p := int(pro[i%4])
			keyIdx := ((i * (p%5 + 7)) ^ (3 * int(pwd[i]))) % 15
			ivIdx := ((i * (int(pro[(i+1)%4])%7 + 0xB)) ^ (5 * int(pwd[(i+3)%15]))) % 15
			key[i] ^= byte(((i ^ p) + int(pwd[keyIdx])<<(i%3)) % 0xFB)
			iv[i] ^= byte((int(pwd[ivIdx])>>(i%2) + ((i * i) ^ int(pro[(i+2)%4]))) % 0xF6)
			key[15] ^= byte(7 * (int(pwd[i]) + ((i + 1) ^ p)) % 0xFD)
			iv[15] ^= byte(11 * int(uint16(int(pwd[i])-((i*2)^int(pro[(i+2)%4])))))
		case version == 0x3F2:
			key[i] ^= byte((int(pwd[(i*7)%15]) + int(pro[i&3])) * i * i)
			iv[i] ^= byte(int(pwd[(i*11)%15]) + int(pro[(i+2)%4]) - i*i)
			key[15] ^= byte(i*3 + int(pwd[i]) + int(pro[i&3]))
			iv[15] ^= byte(i*5 + int(pwd[i]) + int(pro[(i+2)%4]))
		default:
			key[i] ^= byte(int(pwd[(i*7)%15]) + i*i)
			iv[i] ^= byte(int(pwd[(i*11)%15]) - i*i)
			key[15] ^= byte(int(pwd[i]) + i*3)
			iv[15] ^= byte(int(pwd[i]) + i*5)
		}
	}
	key[0], key[4], key[8], key[12] = key[0]^pro[0], key[4]^pro[1], key[8]^pro[2], key[12]^pro[3]
	iv[10], iv[1], iv[4], iv[7] = iv[10]^pro[0], iv[1]^pro[1], iv[4]^pro[2], iv[7]^pro[3]
	return &aesCTR{rk: aesKeyExpansion(key), iv: iv}
}

// AESCTR aplica a data o fluxo CTR da cifra AES modificada do Wolf RPG, que o
// editor Pro também usa nos arquivos de dados.
func AESCTR(key, iv [16]byte, data []byte) {
	(&aesCTR{rk: aesKeyExpansion(key), iv: iv}).xor(data)
}

func (c *aesCTR) xor(data []byte) {
	var state [16]byte
	bi := 16
	for i := range data {
		if bi == 16 {
			state = c.iv
			aesCipher(&state, &c.rk)
			for j := 15; j >= 0; j-- {
				c.iv[j]++
				if c.iv[j] != 0 {
					break
				}
			}
			bi = 0
		}
		data[i] ^= state[bi]
		bi++
	}
}

// posKey é a tabela de 3x256 bytes do XOR por posição.
type posKey [768]byte

func calcSalt(key []byte) [128]byte {
	var salt [128]byte
	if len(key) == 0 {
		return salt
	}
	for i := range salt {
		salt[i] = byte(i/len(key) + int(key[i%len(key)]))
	}
	return salt
}

// newPosKey deriva a tabela a partir da senha de 15 bytes do cabeçalho. other
// seleciona a variante que também mistura a chave textual da versão do jogo; a
// outra mistura proKey, os 4 bytes da chave do editor Pro (nil fora dele).
func newPosKey(pwd, keyString, proKey []byte, other bool, version int) *posKey {
	v35 := isV35(version)
	s0, s1, s2 := int(pwd[2]), int(pwd[5]), int(pwd[12])
	var s3 byte
	if !other {
		for i := 0; i < int(pwd[11])/3; i++ {
			s3 = byte(i) ^ rotr8(s3^pwd[i%15], 3)
		}
	} else {
		for i := 0; i < int(pwd[8])/4; i++ {
			s3 = byte(i) ^ rotr8(s3^pwd[i%15], 2)
		}
	}

	rng := &winRand{state: uint32(s0*s1 + s2 + int(s3))}
	var fac [3]int
	fac[int(s3)%3] = rng.next() % 256
	if !other && v35 {
		fac[1] = rng.next() % 0xFB
	}

	k := &posKey{}
	for i := 0; i < 256; i++ {
		rn := rng.next() & 0xFFFF
		k[i] = byte(fac[0] ^ (rng.next() & 0xFF))
		k[i+256] = byte(fac[1] ^ rn>>8)
		k[i+512] = byte(fac[2] ^ rn&0xFF)
	}
	if !other && len(proKey) >= 3 {
		for j := 0; j < 128; j++ {
			rn := rng.next() & 0xFFFF
			k[j] ^= s3 ^ proKey[2] ^ byte(rn>>8)
			k[j+256] ^= s3 ^ proKey[0] ^ byte(rn)
		}
	}

	if other && len(keyString) > 0 {
		k.mixSalt(calcSalt(keyString), s3, version)
	}
	if v35 {
		// Na 3.5 só os primeiros 256 bytes da tabela valem, e o fluxo usa dois
		// índices em vez de três: a tabela é reescrita para que xor sirva aos dois.
		for i := 0; i < 256; i++ {
			k[256+i] = k[i] ^ byte(7*(256+i))
			k[512+i] = 0
		}
		for i := 0; i < 256; i++ {
			k[i] ^= byte(7 * i)
		}
	}
	return k
}

func (k *posKey) mixSalt(salt [128]byte, s3 byte, version int) {
	modFactor := 7
	if isV35(version) {
		s3 += 0x22
		modFactor = 16
	}
	for i := 0; i < 3; i++ {
		t := int(s3)
		for j := 0; j < 256; j++ {
			skip := false
			curS := int(salt[j&0x7F])
			curS2 := int(salt[(j+i)%0x80])
			curK := int(k[i*256+j])
			sxk := curS ^ curK
			round := (curS2 | curS<<8) % modFactor
			newK := sxk

			switch round {
			case 1:
				if curS2%0xB == 0 {
					newK = curK
				}
			case 2:
				if curS%0x1D == 0 {
					newK = ^sxk & 0xFF
				}
			case 3:
				if (round+j)%0x25 == 0 {
					newK = curS2 ^ sxk
				}
			case 4:
				if (curS+curS2)%97 == 0 {
					newK = curS + sxk
				}
			case 5:
				if (j*round)%0x7B == 0 {
					newK = sxk ^ t
				}
			case 6:
				if curS == 0xFF && curS2 == 0 {
					newK = 0
					skip = true
				}
			case 7:
				if (round+j)%0x33 == 0 || version >= 0x3FC {
					newK ^= curS
				}
			case 8:
				if curS%0x1D == 0 || version >= 0x3FC {
					newK ^= curS
				}
			}

			if (j+i)%(curS%5+1) == 0 {
				newK ^= t & 0xFF
			} else if skip {
				newK = ^sxk & 0xFF
			}
			k[i*256+j] = byte(newK)
			t += i
		}
	}
}

// xor aplica o fluxo de chave a data, que começa na posição start do fluxo.
func (k *posKey) xor(data []byte, start int) {
	for i := range data {
		p := start + i
		data[i] ^= k[p&0xFF] ^ k[256+(p>>8)&0xFF] ^ k[512+(p>>16)&0xFF]
	}
}

// scrambleHeader desfaz a ofuscação dos campos de endereço do cabeçalho de 64 bytes.
func scrambleHeader(head []byte, pwd []byte, version int) {
	rng := &winRand{}
	words := func(off int) {
		for j := 3; j >= 0; j-- {
			v := binary.LittleEndian.Uint16(head[off+j*2:]) ^ uint16(rng.next())
			binary.LittleEndian.PutUint16(head[off+j*2:], v)
		}
	}
	if !isV35(version) {
		rng.state = uint32(int(pwd[0]) + int(pwd[7])*int(pwd[12]))
		for off := 8; off < 40; off += 8 {
			words(off)
		}
		return
	}
	rng.state = uint32(0xC + int(pwd[9])*int(pwd[10]) + int(pwd[3]))
	words(8)
	words(16)
	r0 := uint64(rng.next()) << 17
	r1 := uint64(rng.next()) << 31
	lo := uint32(r0) | uint32(r1) | uint32(rng.next())
	hi := uint32(r0>>32) | uint32(r1>>32)
	binary.LittleEndian.PutUint32(head[24:], binary.LittleEndian.Uint32(head[24:])^lo)
	binary.LittleEndian.PutUint32(head[28:], binary.LittleEndian.Uint32(head[28:])^hi)
	words(32)
}

// v35BodySize é quanto do início do contêiner passa pelo AES na 3.5 (nas versões
// anteriores são sempre 0x400 bytes).
func v35BodySize(size int64, pwd, proKey []byte, version int) int64 {
	seed := uint32(int(pwd[2])*int(pwd[4]) + int(pwd[12]))
	if version >= 0x3FC {
		seed = uint32(int(proKey[0])*int(proKey[1]) + int(pwd[2])*int(pwd[4]) + int(pwd[11]))
	}
	if seed == 0 {
		seed = 1
	}
	next := func() uint32 {
		seed ^= seed << 11
		seed ^= seed >> 19
		seed ^= seed << 7
		return seed
	}
	next()
	if size >= int64(next()%500+800) {
		next()
	}
	body := size - headerSize
	if body >= int64(next()%500+800) {
		body = int64(next()%500 + 800)
	}
	return body
}

// knownKeys são as chaves textuais por versão de criptografia (flags>>16).
var knownKeys = map[int][]byte{
	0x14B: {
		0xCA, 0x08, 0x4C, 0x5D, 0x17, 0x0D, 0xDA, 0xA1, 0xD7, 0x27, 0xC8, 0x41, 0x54, 0x38, 0x82, 0x32,
		0x54, 0xB7, 0xF9, 0x46, 0x8E, 0x13, 0x6B, 0xCA, 0xD0, 0x5C, 0x95, 0x95, 0xE2, 0xDC, 0x03, 0x53,
		0x60, 0x9B, 0x4A, 0x38, 0x17, 0xF3, 0x69, 0x59, 0xA4, 0xC7, 0x9A, 0x43, 0x63, 0xE6, 0x54, 0xAF,
		0xDB, 0xBB, 0x43, 0x58, 0x00,
	},
	0x13A: {
		0x31, 0xF9, 0x01, 0x36, 0xA3, 0xE3, 0x8D, 0x3C, 0x7B, 0xC3, 0x7D, 0x25, 0xAD, 0x63, 0x28, 0x19,
		0x1B, 0xF7, 0x8E, 0x6C, 0xC4, 0xE5, 0xE2, 0x76, 0x82, 0xEA, 0x4F, 0xED, 0x61, 0xDA, 0xE0, 0x44,
		0x5B, 0xB6, 0x46, 0x3B, 0x06, 0xD5, 0xCE, 0xB6, 0x78, 0x58, 0xD0, 0x7C, 0x82, 0x00,
	},
	0x12C: {
		0x0F, 0x53, 0xE1, 0x3E, 0x8E, 0xB5, 0x41, 0x91, 0x52, 0x16, 0x55, 0xAE, 0x34, 0xC9, 0x8F, 0x79,
		0x59, 0x2F, 0x59, 0x6B, 0x95, 0x19, 0x9B, 0x1B, 0x35, 0x9A, 0x2F, 0xDE, 0xC9, 0x7C, 0x12, 0x96,
		0xC3, 0x14, 0xB5, 0x0F, 0x53, 0xE1, 0x3E, 0x8E, 0x00,
	},
}
