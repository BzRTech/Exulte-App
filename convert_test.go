package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestGoDecoders(t *testing.T) {
	dir := os.Getenv("TESTFILES")
	if dir == "" {
		t.Skip()
	}
	out := os.Getenv("TESTOUT")
	for _, n := range []string{"aiff16.aiff", "aiff24.aif", "aifc_sowt.aifc", "wav_ulaw.wav", "wav_alaw.wav", "wav_f64.wav", "som.au", "wav_u8.wav"} {
		src := filepath.Join(dir, n)
		head := make([]byte, 4096)
		f, _ := os.Open(src)
		k, _ := f.Read(head)
		f.Close()
		p := sniff(head[:k], filepath.Ext(n))
		dst := filepath.Join(out, n+".out.wav")
		err := convertWithGo(src, dst)
		t.Logf("%-16s kind=%d label=%-8s err=%v", n, p.kind, p.label, err)
	}
}

// lê o WAV gerado e devolve canais, bits e o bloco "data"
func readOutWav(t *testing.T, path string) (ch, bits int, data []byte) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) < 44 || string(b[0:4]) != "RIFF" || string(b[36:40]) != "data" {
		t.Fatalf("WAV de saída inválido: % x", b[:min(len(b), 44)])
	}
	n := int(binary.LittleEndian.Uint32(b[40:44]))
	return int(binary.LittleEndian.Uint16(b[22:24])), int(binary.LittleEndian.Uint16(b[34:36])), b[44 : 44+n]
}

func TestWritePCMInteiroMaiorQue32Bits(t *testing.T) {
	// amostra de 64 bits little-endian: 0x7FFF0000_00000000 -> 32 bits 0x7FFF0000
	in := make([]byte, 8)
	binary.LittleEndian.PutUint64(in, 0x7FFF000000000000)
	dst := filepath.Join(t.TempDir(), "out.wav")
	if err := writePCM(dst, pcmSpec{ch: 1, rate: 8000, bits: 64, signed: true}, bytes.NewReader(in)); err != nil {
		t.Fatal(err)
	}
	_, bits, data := readOutWav(t, dst)
	if bits != 32 || len(data) != 4 || binary.LittleEndian.Uint32(data) != 0x7FFF0000 {
		t.Fatalf("bits=%d data=% x", bits, data)
	}
}
