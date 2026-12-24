package unity

// sigReader lê assinaturas comprimidas ECMA-335 (#Blob).
type sigReader struct {
	data []byte
	pos  int
	// nesting é o nível do tipo em leitura dentro da assinatura.
	nesting int
}

func newSigReader(data []byte) *sigReader {
	return &sigReader{data: data}
}

func (s *sigReader) peek() (byte, bool) {
	if s.pos >= len(s.data) {
		return 0, false
	}
	return s.data[s.pos], true
}

func (s *sigReader) readByte() (byte, bool) {
	if s.pos >= len(s.data) {
		return 0, false
	}
	b := s.data[s.pos]
	s.pos++
	return b, true
}

// readArgCount lê o número de argumentos de um tipo genérico, que ocupam ao menos
// um byte cada na assinatura.
func (s *sigReader) readArgCount() (uint32, bool) {
	n, ok := s.readCompressedUint()
	return n, ok && int(n) <= len(s.data)-s.pos
}

func (s *sigReader) readCompressedUint() (uint32, bool) {
	b0, ok := s.readByte()
	if !ok {
		return 0, false
	}
	if (b0 & 0x80) == 0 {
		return uint32(b0), true
	}
	if (b0 & 0xC0) == 0x80 {
		b1, ok := s.readByte()
		if !ok {
			return 0, false
		}
		return uint32(b0&0x3F)<<8 | uint32(b1), true
	}
	if (b0 & 0xE0) == 0xC0 {
		b1, ok1 := s.readByte()
		b2, ok2 := s.readByte()
		b3, ok3 := s.readByte()
		if !ok1 || !ok2 || !ok3 {
			return 0, false
		}
		return uint32(b0&0x1F)<<24 | uint32(b1)<<16 | uint32(b2)<<8 | uint32(b3), true
	}
	return 0, false
}
