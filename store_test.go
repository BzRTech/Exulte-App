package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"unicode/utf8"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func withMissingAudio(t *testing.T, s *Store) {
	t.Helper()
	p := s.Project()
	// depois dos efeitos padrão (áudios reais), para o zip já ter dados gravados
	p.Effects = append(p.Effects, Effect{ID: "e9", Name: "Sumido", File: "nao-existe.mp3"})
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
}

func TestExportComAudioAusenteNaoEscreveZipQuebrado(t *testing.T) {
	s := newTestStore(t)
	withMissingAudio(t, s)
	var buf bytes.Buffer
	if err := s.Export(&buf); err == nil {
		t.Fatal("esperava erro de áudio ausente")
	}
	if buf.Len() != 0 {
		t.Fatalf("escreveu %d bytes de um .zip incompleto", buf.Len())
	}
}

func TestExportHTTPComAudioAusenteResponde500(t *testing.T) {
	s := newTestStore(t)
	withMissingAudio(t, s)
	h := newServer(s, newConverter(s.dir, t.Logf), &pendingQueue{}, s.dir, fstest.MapFS{})
	req := httptest.NewRequest("GET", "/api/export", nil)
	req.Host = "127.0.0.1:1234"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status %d, esperava 500", rec.Code)
	}
	if cd := rec.Header().Get("Content-Disposition"); cd != "" {
		t.Fatalf("não deveria oferecer download: %q", cd)
	}
}

func TestExportERestoreIdaEVolta(t *testing.T) {
	s := newTestStore(t)
	p := s.Project()
	p.Name = "Peça"
	p.Script = "CENA 1\nfala"
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := s.Export(&buf); err != nil {
		t.Fatal(err)
	}
	zipPath := writeTemp(t, "backup.zip", buf.Bytes())
	other := newTestStore(t)
	got, err := other.Restore(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Peça" || got.Script != p.Script || len(got.Effects) != len(p.Effects) {
		t.Fatalf("restaurado diferente: %+v", got)
	}
	for _, e := range got.Effects {
		if fp, ok := other.AudioPath(e.File); !ok || !fileExists(fp) {
			t.Fatalf("áudio %q não restaurado", e.File)
		}
	}
}

func TestRoteiroLongoTruncadoSemQuebrarCaractere(t *testing.T) {
	s := newTestStore(t)
	p := s.Project()
	p.Script = strings.Repeat("a", 2<<20-1) + "é fim"
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	got := s.Project().Script
	if !utf8.ValidString(got) || len(got) > 2<<20 {
		t.Fatalf("roteiro inválido: %d bytes, utf8=%v", len(got), utf8.ValidString(got))
	}
}
