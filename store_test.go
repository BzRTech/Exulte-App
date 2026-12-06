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

func TestGuardSoAceitaPedidosLocaisComCabecalho(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) })
	h := guard(ok)
	cases := []struct {
		method, host, header string
		want                 int
	}{
		{"GET", "127.0.0.1:5000", "", http.StatusTeapot},
		{"GET", "localhost:5000", "", http.StatusTeapot},
		{"GET", "evil.example:5000", "", http.StatusForbidden}, // DNS rebinding
		{"GET", "127.0.0.1", "", http.StatusForbidden},         // sem porta
		{"PUT", "127.0.0.1:5000", "", http.StatusForbidden},    // escrita sem X-Deixa
		{"POST", "127.0.0.1:5000", "1", http.StatusTeapot},
		{"POST", "evil.example:5000", "1", http.StatusForbidden},
	}
	for _, c := range cases {
		req := httptest.NewRequest(c.method, "/api/project", nil)
		req.Host = c.host
		if c.header != "" {
			req.Header.Set("X-Deixa", c.header)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s %s X-Deixa=%q: %d, esperava %d", c.method, c.host, c.header, rec.Code, c.want)
		}
	}
}

func TestAudioPathRecusaCaminhosForaDaPasta(t *testing.T) {
	s := newTestStore(t)
	for _, name := range []string{"../projeto.json", "..\\x.mp3", "a/b.mp3", ".entrada-1", "", "A.MP3"} {
		if _, ok := s.AudioPath(name); ok {
			t.Errorf("aceitou %q", name)
		}
	}
	if _, ok := s.AudioPath("abc123.mp3"); !ok {
		t.Error("recusou nome válido")
	}
}

func TestExportCheck(t *testing.T) {
	s := newTestStore(t)
	h := newServer(s, newConverter(s.dir, t.Logf), &pendingQueue{}, s.dir, fstest.MapFS{})
	get := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/export-check", nil)
		req.Host = "127.0.0.1:1234"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if rec := get(); rec.Code != http.StatusNoContent {
		t.Fatalf("projeto íntegro: status %d", rec.Code)
	}
	withMissingAudio(t, s)
	rec := get()
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "nao-existe.mp3") {
		t.Fatalf("áudio ausente: status %d body %s", rec.Code, rec.Body.String())
	}
}
