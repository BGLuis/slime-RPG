package dxa

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Chave dos contêineres do Wolf RPG Editor Pro. O editor não usa uma chave fixa
// por versão: ela vem cifrada no arquivo de chave do jogo (Game.wolf e
// similares), que tem extensão de contêiner mas não é um.
//
// Porte do UberWolf (https://github.com/Sinflower/UberWolf, Copyright (c)
// Sinflower, licença MIT).

// proKeyHeader são os bytes em claro no início do arquivo de chave.
const proKeyHeader = 30

var proKeyNames = []string{"game", "list", "data2", "gamefile", "basicdata2"}

// IsProKeyFile indica se path é o arquivo de chave de um jogo do editor Pro:
// tem nome e extensão de contêiner, mas não é um.
func IsProKeyFile(path string) bool {
	ext := filepath.Ext(path)
	stem := strings.ToLower(strings.TrimSuffix(filepath.Base(path), ext))
	if !strings.EqualFold(ext, ".wolf") || !slices.Contains(proKeyNames, stem) {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	magic := make([]byte, 2)
	_, err = io.ReadFull(f, magic)
	return err == nil && string(magic) != "DX"
}

func findProKey(dir string) []byte {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		if e.IsDir() || !IsProKeyFile(path) {
			continue
		}
		if data, err := os.ReadFile(path); err == nil {
			if key, err := proKey(data); err == nil {
				return key
			}
		}
	}
	return nil
}

// proRNG é o estado dos três geradores encadeados que o editor usa para
// derivar a chave AES do arquivo de chave.
type proRNG struct {
	seed1, seed2, counter uint32
	data                  [32][256]uint32
}

func (r *proRNG) rng1() uint32 {
	s := r.seed1
	p := s ^ ((s<<11 ^ s) >> 8)
	state := 1664525*(s<<11^p) + 1013904223
	if (13*p+95)&1 == 0 {
		state ^= state / 8
	} else {
		state ^= state * 4
	}
	if state&0x400 != 0 {
		state ^= state << 21
		state ^= state >> 9
	} else {
		state ^= state * 4
		state ^= state >> 22
	}
	if state&0xFFFFF == 0 {
		state += 256
	}
	r.seed1 = state
	return state
}

func (r *proRNG) rng2() uint32 {
	s := r.seed1
	state := 1664525*s + 1013904223
	shift := s&7 + 1
	switch state % 3 {
	case 0:
		state ^= state << shift
	case 1:
		state ^= state >> shift
	default:
		state = ^state + state<<shift
	}
	switch {
	case state == 0:
		state = 0x173BEF
	case uint16(state) == 0:
		state ^= 0x55AA55AA
	}
	r.seed1 = state
	return state
}

func (r *proRNG) rng3() uint32 {
	s := r.seed2
	state := 1566083941*s ^ 292331520*s
	state ^= state>>17 ^ 32*(state^state>>17)
	state = 69069 * (state ^ (state^state>>11)&0x3FFFFFFF)
	if state == 0 {
		state = 1566083941
	} else {
		if uint16(state) == 0 {
			state ^= 0x59A6F141
		}
		if state&0xFFFFF == 0 {
			state += 256
		}
	}
	r.seed2 = state
	return state
}

func (r *proRNG) chain(row *[256]uint32) {
	for i := range row {
		rn := r.rng2()
		d := rn ^ r.rng3()
		r.counter++
		c := r.counter
		if c&1 == 0 {
			d += r.rng3()
		}
		if c%3 == 0 {
			d ^= r.rng1() + 3
		}
		if c%7 == 0 {
			d += r.rng3() + 1
		}
		if c&7 == 0 {
			d *= r.rng1()
		}
		if (uint32(i)+r.seed1)%5 == 0 {
			d ^= r.rng1()
		}
		if c%9 == 0 {
			d += r.rng2() + 4
		}
		if c%0x18 == 0 {
			d += r.rng2() + 7
		}
		if c%0x1F == 0 {
			d += 3 * r.rng3()
		}
		if c%0x3D == 0 {
			d += r.rng3() + 1
		}
		if c%0xA1 == 0 {
			d += r.rng2()
		}
		if uint16(rn) == 256 {
			d += 3 * r.rng3()
		}
		row[i] = d
	}
}

func (r *proRNG) mix(a2, a3 uint32, idx int, out *[48]byte) {
	rounds := 20
	for i := 0; i < rounds; i++ {
		row := (a2 ^ r.rng1()) & 0x1F
		col := (a3 ^ r.rng2()) & 0xFF
		a3 = r.data[row][col]
		switch (a2 + r.counter) % 20 {
		case 1:
			r.chain(&r.data[(a2+5)&0x1F])
		case 2:
			a3 ^= r.rng1()
		case 5:
			if a2&0xFFFFF == 0 {
				out[idx] ^= byte(r.rng3())
			}
		case 9, 14:
			out[r.rng2()%48] += byte(a3)
		case 11:
			out[idx] ^= byte(r.rng1())
		case 17:
			rounds = min(rounds+1, 50)
		case 19:
			if uint16(a2) == 0 {
				out[idx] ^= byte(r.rng2())
			}
		}
		a2 += r.rng3()
	}
	out[idx] += byte(a3)
}

// proKey calcula a chave dos contêineres a partir do conteúdo do arquivo de
// chave: a chave textual seguida de um terminador e de 4 bytes.
func proKey(keyFile []byte) ([]byte, error) {
	if len(keyFile) <= proKeyHeader+1 {
		return nil, fmt.Errorf("%w: Pro key file too short", ErrUnsupported)
	}
	// 0xA0 e 0xF1 marcam os esquemas anteriores do editor Pro (chave RSA e ChaCha20).
	if keyFile[0] == 0xA0 || keyFile[0] == 0xF1 {
		return nil, fmt.Errorf("%w: Pro key file of scheme %#x", ErrUnsupported, keyFile[0])
	}
	b := bytes.Clone(keyFile)
	size := uint32(len(b) - proKeyHeader - 1)
	v1 := size/3 + 71
	v2 := size ^ 0x70
	v3 := size%1200 + 152
	v4 := size*3 + 85
	seed := [4]byte{byte(v1) + b[3], byte(v3) + b[7], byte(v2) + b[5], byte(v4) + b[6]}

	rng := &proRNG{seed1: uint32(seed[0]), seed2: uint32(seed[1])}
	for i := range rng.data {
		rng.chain(&rng.data[i])
	}
	var mixed [48]byte
	for i := range mixed {
		rng.mix(uint32(i)+uint32(seed[3]), uint32(seed[2])-uint32(i), i, &mixed)
	}
	var order [48]byte
	for i := range order {
		order[i] = byte(i)
	}
	shuffle := &winRand{state: uint32(seed[1] ^ seed[2])}
	for i := range order {
		j := shuffle.next() % len(order)
		order[i], order[j] = order[j], order[i]
	}
	var key, iv [16]byte
	for i := range key {
		key[i], iv[i] = mixed[order[i]], mixed[order[16+i]]
	}
	AESCTR(key, iv, b[proKeyHeader:proKeyHeader+int(size)])

	step := int(b[4]) + (int(b[3])*int(b[6]))&0x3FF
	for gcd(int(size), step) > 1 {
		step++
	}
	out := make([]byte, 0, int(b[19])+5)
	for i := 0; i < int(b[19]); i++ {
		at := (i*step)%int(size) + proKeyHeader + int(b[7])
		if at >= len(b) {
			return nil, fmt.Errorf("%w: Pro key file too short", ErrUnsupported)
		}
		out = append(out, b[at])
	}
	return append(out, 0, byte(v4^v1), byte(v3+v2), byte(v2-v4), byte(v2*v4)), nil
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}
