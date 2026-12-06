package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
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

// allocated mede quantos bytes f aloca na heap.
func allocated(f func()) uint64 {
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	f()
	runtime.ReadMemStats(&b)
	return b.TotalAlloc - a.TotalAlloc
}

func le32(v uint32) []byte { return binary.LittleEndian.AppendUint32(nil, v) }
func be32(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }

func writeTemp(t *testing.T, name string, parts ...[]byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, bytes.Join(parts, nil), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// fmt de PCM 16 bits com o número de canais pedido
func wavFmt(ch uint16) []byte {
	b := []byte("fmt ")
	b = append(b, le32(16)...)
	b = binary.LittleEndian.AppendUint16(b, 1)
	b = binary.LittleEndian.AppendUint16(b, ch)
	b = append(b, le32(8000)...)
	b = append(b, le32(8000*2*uint32(ch))...)
	b = binary.LittleEndian.AppendUint16(b, 2*ch)
	return binary.LittleEndian.AppendUint16(b, 16)
}

func TestArquivosMalformadosNaoAlocamGigabytes(t *testing.T) {
	huge := uint32(0xFFFFFFF0)
	cases := map[string]string{
		"wav fmt enorme":   writeTemp(t, "a.wav", []byte("RIFF"), le32(100), []byte("WAVEfmt "), le32(huge), make([]byte, 16)),
		"wav ds64 enorme":  writeTemp(t, "b.wav", []byte("RF64"), le32(100), []byte("WAVEds64"), le32(huge), make([]byte, 28)),
		"aiff COMM enorme": writeTemp(t, "c.aiff", []byte("FORM"), be32(100), []byte("AIFFCOMM"), be32(huge), make([]byte, 18)),
		"wav 65535 canais": writeTemp(t, "d.wav", []byte("RIFF"), le32(100), []byte("WAVE"), wavFmt(65535), []byte("data"), le32(4), make([]byte, 4)),
	}
	for name, src := range cases {
		var err error
		n := allocated(func() { err = convertWithGo(src, filepath.Join(t.TempDir(), "out.wav")) })
		if n > 64<<20 {
			t.Errorf("%s: alocou %d MB", name, n>>20)
		}
		if err == nil {
			t.Errorf("%s: esperava erro", name)
		}
	}
}

func TestConverteWavMuLaw(t *testing.T) {
	f := wavFmt(1)
	binary.LittleEndian.PutUint16(f[8:], 7)  // μ-law
	binary.LittleEndian.PutUint16(f[20:], 1) // block align
	binary.LittleEndian.PutUint16(f[22:], 8) // bits
	src := writeTemp(t, "ulaw.wav", []byte("RIFF"), le32(100), []byte("WAVE"), f, []byte("data"), le32(2), []byte{0xFF, 0x00})
	dst := filepath.Join(t.TempDir(), "out.wav")
	if err := convertWithGo(src, dst); err != nil {
		t.Fatal(err)
	}
	ch, bits, data := readOutWav(t, dst)
	if ch != 1 || bits != 16 || len(data) != 4 {
		t.Fatalf("ch=%d bits=%d data=% x", ch, bits, data)
	}
	if a, b := int16(binary.LittleEndian.Uint16(data)), int16(binary.LittleEndian.Uint16(data[2:])); a != 0 || b != -32124 {
		t.Fatalf("amostras %d %d", a, b)
	}
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestSniff(t *testing.T) {
	cases := []struct {
		name string
		head []byte
		ext  string
		kind kind
		out  string
	}{
		{"wav pcm", append([]byte("RIFF\x00\x00\x00\x00WAVE"), wavFmt(2)...), "wav", kindNative, "wav"},
		{"aiff", []byte("FORM\x00\x00\x00\x00AIFF"), "", kindGo, "aiff"},
		{"flac", []byte("fLaC\x00"), "", kindNative, "flac"},
		{"opus", []byte("OggS\x00"), ".opus", kindMaybe, "opus"},
		{"mp3 id3", []byte("ID3\x04"), "", kindMaybe, "mp3"},
		{"mp3 frame", []byte{0xFF, 0xFB, 0x90}, "", kindNative, "mp3"},
		{"mp2 frame", []byte{0xFF, 0xFD, 0x90}, "", kindSystem, "mp2"},
		{"aac adts", []byte{0xFF, 0xF1, 0x50}, "", kindNative, "aac"},
		{"midi", []byte("MThd\x00"), "mid", kindNotAudio, "mid"},
		{"desconhecido", []byte("????"), "", kindUnknown, "bin"},
	}
	for _, c := range cases {
		p := sniff(c.head, c.ext)
		if p.kind != c.kind || p.ext != c.out {
			t.Errorf("%s: kind=%d ext=%q, esperava kind=%d ext=%q", c.name, p.kind, p.ext, c.kind, c.out)
		}
	}
}

func TestConverteWavComMuitosCanaisReais(t *testing.T) {
	// Ambisonics de 8ª ordem: 81 canais
	src := writeTemp(t, "amb.wav", []byte("RIFF"), le32(100), []byte("WAVE"), wavFmt(81), []byte("data"), le32(81*2), make([]byte, 81*2))
	dst := filepath.Join(t.TempDir(), "out.wav")
	if err := convertWithGo(src, dst); err != nil {
		t.Fatal(err)
	}
	if ch, _, _ := readOutWav(t, dst); ch != 81 {
		t.Fatalf("canais %d", ch)
	}
}
