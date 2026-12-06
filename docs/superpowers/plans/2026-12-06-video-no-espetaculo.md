# Vídeo no espetáculo — plano de implementação

> **Para agentes:** SUB-SKILL OBRIGATÓRIA: use superpowers:subagent-driven-development (recomendado) ou superpowers:executing-plans para executar este plano tarefa por tarefa. Os passos usam checkbox (`- [ ]`).

**Objetivo:** uma cena da sequência pode ser um vídeo (MP4 H.264/WebM): o som passa pela mesa como uma música e a imagem aparece numa prévia na mesa e em tela cheia num projetor (2º monitor).

**Arquitetura:** o elemento `music` da mesa vira um `<video>` (toca músicas e vídeos; é a prévia). A mesa espelha o transporte num `BroadcastChannel('deixa-projetor')`; a página `projetor.html` toca o mesmo arquivo, muda, e corrige o atraso a cada pulso. No Windows, o Go cria a janela do projetor como 2ª janela WebView2, sem bordas, no 2º monitor.

**Tecnologias:** Go 1.24 (`net/http`, `golang.org/x/sys/windows`, `github.com/jchv/go-webview2`), JavaScript sem build (scripts clássicos), Playwright 1.63 + `node:test` para testes de interface.

**Spec:** `docs/superpowers/specs/2026-12-06-video-no-espetaculo-design.md`

## Restrições globais

- Formatos de vídeo com imagem: **só MP4 (H.264) e WebM**. Os demais entram só como áudio, com o aviso *"«nome» entrou só como áudio. Para ver a imagem, exporte em MP4 (H.264)."*
- `projeto.json` compatível: campo novo `video` é opcional (`omitempty`); nenhuma migração.
- Projetor **sempre mudo**; o som sai só da mesa (volume, EQ, "Parar tudo" valem).
- Tela do projetor e da prévia: **preta** antes do play, após o fim e após Parar; **quadro parado** no pause.
- Correção de atraso: `|d| > 0,5 s` → seek; `0,04 s < |d| ≤ 0,5 s` → `playbackRate` 1,05/0,95 até `|d| < 0,01 s`; senão 1.
- Pulso da mesa a cada 250 ms; sem pulso por 2 s com "tocando", o projetor pausa no último quadro (não fica preto).
- Projetor no Windows: **nunca destruir a janela** (o `WM_DESTROY` encerraria o app — todas as janelas do `go-webview2` dividem um laço de mensagens); fechar = esconder. Não roubar o foco da mesa.
- Textos da interface em português; commits em Conventional Commits em português.
- Nenhum teste existente pode ser apagado ou enfraquecido.

## Como rodar as verificações

- **Go:** o `go.mod` tem `replace` para `../deps`. Onde essa pasta não existir (ex.: este contêiner), use um modfile sem os `replace`:
  `GOFLAGS=-modfile=/tmp/claude-0/s/601061274418/scratchpad/test.mod go test ./...`
  (o `test.mod`/`test.sum` são cópias do `go.mod` com `go mod edit -dropreplace` para os três módulos). Na máquina do autor, basta `go test ./...`.
- **Build Windows:** `GOOS=windows go build -o /dev/null .` (com o mesmo `GOFLAGS` no contêiner).
- **Interface (a partir da Tarefa 3):** `cd e2e && npm test` (no contêiner, **sem** `npm install`: o Playwright já está instalado globalmente; exporte o `GOFLAGS` acima antes). Os testes compilam a versão sem janela (não-Windows): rode no Linux, macOS ou WSL.

## Estrutura de arquivos

| Arquivo | Responsabilidade |
|---|---|
| `store.go` (mod.) | campo `Track.Video` |
| `server.go` (mod.) | content-type de vídeo; rotas `/api/projector`; `newServer` recebe o projetor |
| `convert.go` (mod.) | `.m4v` guardado como `.mp4` |
| `projector.go` (novo) | interface `projectorWindow`, `browserProjector` (abre no navegador), `pickProjectorRect` |
| `projector_windows.go` (novo) | janela nativa do projetor (monitores, estilo, subclasse do `WM_CLOSE`) |
| `ui_windows.go` / `ui_other.go` (mod.) | `newProjector`; `webviewDataPath` |
| `main.go` (mod.) | cria o projetor e passa ao servidor |
| `web/sync.js` (novo) | `correcao(diff, rateAtual)` — regra pura de correção de atraso |
| `web/projetor.html`, `web/projetor.js` (novos) | página do projetor (segue a mesa) |
| `web/projetor-mesa.js` (novo) | lado da mesa: canal, pulso, botão e indicador do projetor |
| `web/app.js`, `web/index.html`, `web/style.css` (mod.) | `<video>` como player, prévia, importação de vídeo |
| `e2e/` (novo) | `package.json`, `servidor.js`, testes Playwright e `fixtures/` |

---

### Tarefa 1: dados — faixa de vídeo, content-type e `.m4v`

**Arquivos:**
- Modificar: `store.go` (struct `Track`), `server.go` (`contentTypeFor`), `convert.go` (`sniff`, caso `ftyp`)
- Testes: `store_test.go`, `convert_test.go`

**Interfaces:**
- Produz: `Track.Video bool` com tag `json:"video,omitempty"`; `contentTypeFor(".mp4") == "video/mp4"`, `contentTypeFor(".webm") == "video/webm"`; `sniff(ftypHead, "m4v").ext == "mp4"`.

- [ ] **Passo 1: testes que falham.** Acrescente ao fim de `store_test.go`:

```go
func TestFaixaDeVideoSobreviveSalvarEBackup(t *testing.T) {
	s := newTestStore(t)
	p := s.Project()
	fp, _ := s.AudioPath("cena.webm")
	if err := os.WriteFile(fp, []byte("conteúdo"), 0o644); err != nil {
		t.Fatal(err)
	}
	p.Tracks = []Track{{ID: "v1", Name: "Abertura", File: "cena.webm", Video: true, Cues: []Cue{}}}
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(s.dir, "projeto.json"))
	if !strings.Contains(string(b), `"video": true`) {
		t.Fatalf("projeto.json sem o campo video:\n%s", b)
	}
	var buf bytes.Buffer
	if err := s.Export(&buf); err != nil {
		t.Fatal(err)
	}
	other := newTestStore(t)
	got, err := other.Restore(writeTemp(t, "b.zip", buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Tracks) != 1 || !got.Tracks[0].Video {
		t.Fatalf("vídeo perdido no backup: %+v", got.Tracks)
	}
}

func TestMusicaNaoGravaCampoVideo(t *testing.T) {
	s := newTestStore(t)
	p := s.Project()
	p.Tracks = []Track{{ID: "m1", Name: "Valsa", File: "valsa.mp3", Cues: []Cue{}}}
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(s.dir, "projeto.json"))
	if strings.Contains(string(b), `"video"`) {
		t.Fatal("música não deveria gravar o campo video (compatibilidade com a 2.0)")
	}
}

func TestContentTypeDeVideo(t *testing.T) {
	for name, want := range map[string]string{
		"a.mp4": "video/mp4", "a.webm": "video/webm", "a.weba": "audio/webm",
		"a.m4a": "audio/mp4", "a.mp3": "audio/mpeg",
	} {
		if got := contentTypeFor(name); got != want {
			t.Errorf("%s: %q, esperava %q", name, got, want)
		}
	}
}
```

Ajuste os imports de `store_test.go` para incluir `"os"` e `"path/filepath"`.

Em `convert_test.go`, acrescente à tabela de `TestSniff` (antes da linha `{"desconhecido", ...}`):

```go
		{"m4v", []byte("\x00\x00\x00\x20ftypM4V "), "m4v", kindMaybe, "mp4"},
		{"mp4", []byte("\x00\x00\x00\x20ftypisom"), "mp4", kindMaybe, "mp4"},
```

- [ ] **Passo 2: rode e veja falhar.**
Run: `go test -run 'Video|ContentType|Sniff' ./...`
Expected: FAIL — `unknown field Video in struct literal`. Depois de adicionar o campo (passo 3), os outros falham por `video/mp4` ≠ `audio/mp4` e `m4v` → `m4a`.

- [ ] **Passo 3: implemente.** Em `store.go`, no `type Track struct`, depois de `Cues`:

```go
	Cues     []Cue   `json:"cues"`
	Video    bool    `json:"video,omitempty"` // cena de vídeo (imagem no projetor)
```

Em `server.go`, `contentTypeFor`, troque os casos `.mp4` e `.webm`:

```go
	case ".mp4":
		return "video/mp4"
	case ".flac":
		return "audio/flac"
	case ".webm":
		return "video/webm"
	case ".weba":
		return "audio/webm"
	}
```

(o `case ".webm", ".weba":` antigo deixa de existir.)

Em `convert.go`, no caso `has(4, "ftyp")` do `sniff`:

```go
	case has(4, "ftyp"):
		e := "m4a"
		switch ext {
		case "mp4", "m4a", "m4b", "m4r", "m4v", "mov", "3gp", "3g2":
			e = ext
		}
		if e == "m4b" || e == "m4r" {
			e = "m4a"
		}
		if e == "m4v" {
			e = "mp4"
		}
```

- [ ] **Passo 4: rode tudo.** `go vet ./... && go test ./...` → PASS. `GOOS=windows go build -o /dev/null .` → OK.

- [ ] **Passo 5: commit.**

```bash
git add store.go server.go convert.go store_test.go convert_test.go
git commit -m "feat: faixa de vídeo no projeto e content-type de vídeo"
```

---

### Tarefa 2: API do projetor (`/api/projector`) e versão "navegador"

**Arquivos:**
- Criar: `projector.go`
- Modificar: `server.go` (`newServer`), `main.go`, `ui_other.go`, `ui_windows.go`
- Testes: `store_test.go`

**Interfaces:**
- Produz:
  - `type projectorWindow interface { SetOpen(open bool) error; IsOpen() bool }`
  - `type browserProjector struct` (abre `url` no navegador; respeita `DEIXA_SEM_NAVEGADOR`)
  - `func newProjector(url string) projectorWindow` (por plataforma)
  - `newServer(store *Store, conv *Converter, pending *pendingQueue, dataDir string, web fs.FS, proj projectorWindow) http.Handler`
  - `GET /api/projector` → `{"open": bool}`; `POST /api/projector` com `{"open": bool}` → `{"open": bool}` ou 500 `{"error": ...}`

- [ ] **Passo 1: testes que falham.** Em `store_test.go`, crie o helper e o fake, e troque as duas chamadas existentes `newServer(s, newConverter(s.dir, t.Logf), &pendingQueue{}, s.dir, fstest.MapFS{})` por `newTestServer(t, s, &fakeProjector{})`:

```go
type fakeProjector struct {
	open bool
	err  error
}

func (f *fakeProjector) SetOpen(open bool) error {
	if f.err != nil {
		return f.err
	}
	f.open = open
	return nil
}
func (f *fakeProjector) IsOpen() bool { return f.open }

func newTestServer(t *testing.T, s *Store, proj projectorWindow) http.Handler {
	t.Helper()
	return newServer(s, newConverter(s.dir, t.Logf), &pendingQueue{}, s.dir, fstest.MapFS{}, proj)
}

func doReq(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "127.0.0.1:1234"
	req.Header.Set("X-Deixa", "1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAPIProjetor(t *testing.T) {
	proj := &fakeProjector{}
	h := newTestServer(t, newTestStore(t), proj)
	if rec := doReq(h, "GET", "/api/projector", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"open":false`) {
		t.Fatalf("GET inicial: %d %s", rec.Code, rec.Body)
	}
	if rec := doReq(h, "POST", "/api/projector", `{"open":true}`); rec.Code != 200 || !proj.open || !strings.Contains(rec.Body.String(), `"open":true`) {
		t.Fatalf("abrir: %d %s", rec.Code, rec.Body)
	}
	if rec := doReq(h, "POST", "/api/projector", `{"open":false}`); rec.Code != 200 || proj.open {
		t.Fatalf("fechar: %d %s", rec.Code, rec.Body)
	}
	if rec := doReq(h, "POST", "/api/projector", `lixo`); rec.Code != 400 {
		t.Fatalf("pedido inválido: %d", rec.Code)
	}
	proj.err = errors.New("sem monitor")
	if rec := doReq(h, "POST", "/api/projector", `{"open":true}`); rec.Code != 500 || !strings.Contains(rec.Body.String(), "sem monitor") {
		t.Fatalf("erro: %d %s", rec.Code, rec.Body)
	}
}

func TestBrowserProjector(t *testing.T) {
	t.Setenv("DEIXA_SEM_NAVEGADOR", "1")
	p := &browserProjector{url: "http://127.0.0.1:1/projetor.html"}
	if p.IsOpen() {
		t.Fatal("começa fechado")
	}
	if err := p.SetOpen(true); err != nil || !p.IsOpen() {
		t.Fatalf("abrir: %v", err)
	}
	if err := p.SetOpen(false); err != nil || p.IsOpen() {
		t.Fatalf("fechar: %v", err)
	}
}
```

Acrescente `"errors"` aos imports de `store_test.go`.

- [ ] **Passo 2: rode e veja falhar.** `go test ./...` → FAIL de compilação (`undefined: projectorWindow`, `too many arguments in call to newServer`).

- [ ] **Passo 3: crie `projector.go`:**

```go
package main

// Saída de vídeo para o projetor. A mesa abre e fecha a janela pelo servidor
// (POST /api/projector); a página projetor.html segue a mesa sozinha.

import (
	"os"
	"sync"
)

// projectorWindow abre e fecha a janela do projetor.
type projectorWindow interface {
	SetOpen(open bool) error
	IsOpen() bool
}

// browserProjector abre o projetor numa aba do navegador: usado fora do
// Windows e quando o WebView2 não está instalado. DEIXA_SEM_NAVEGADOR=1
// (testes automáticos) só registra o estado, sem abrir nada.
type browserProjector struct {
	url  string
	mu   sync.Mutex
	open bool
}

func (p *browserProjector) SetOpen(open bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if open && !p.open && os.Getenv("DEIXA_SEM_NAVEGADOR") == "" {
		openBrowser(p.url)
	}
	p.open = open
	return nil
}

func (p *browserProjector) IsOpen() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.open
}
```

- [ ] **Passo 4: rotas no `server.go`.** Mude a assinatura e acrescente as rotas antes de `return guard(mux)`:

```go
func newServer(store *Store, conv *Converter, pending *pendingQueue, dataDir string, web fs.FS, proj projectorWindow) http.Handler {
```

```go
	mux.HandleFunc("GET /api/projector", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]bool{"open": proj.IsOpen()})
	})
	mux.HandleFunc("POST /api/projector", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Open bool `json:"open"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&req); err != nil {
			httpError(w, "pedido inválido", http.StatusBadRequest)
			return
		}
		if err := proj.SetOpen(req.Open); err != nil {
			log.Println("projetor:", err)
			httpError(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]bool{"open": proj.IsOpen()})
	})
```

- [ ] **Passo 5: `newProjector` por plataforma.** Em `ui_other.go`, acrescente:

```go
func newProjector(url string) projectorWindow { return &browserProjector{url: url} }
```

Em `ui_windows.go`, acrescente (provisório; a Tarefa 6 troca pela janela nativa):

```go
func newProjector(url string) projectorWindow { return &browserProjector{url: url} }
```

- [ ] **Passo 6: `main.go`.** Troque o trecho que cria o servidor e o `url` para que o `url` venha antes:

```go
	web, _ := fs.Sub(webFiles, "web")
	url := fmt.Sprintf("http://%s/", ln.Addr())
	proj := newProjector(url + "projetor.html")
	srv := &http.Server{Handler: newServer(store, conv, pending, dir, web, proj), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Println("servidor:", err)
		}
	}()
	log.Println("Deixa", appVersion, "em", url, "dados em", dir, "ffmpeg:", conv.ffmpeg)
```

(remova a linha antiga `url := fmt.Sprintf("http://%s/", ln.Addr())`.)

- [ ] **Passo 7: rode tudo.** `gofmt -l . && go vet ./... && go test ./...` → PASS; `GOOS=windows go build -o /dev/null .` → OK.

- [ ] **Passo 8: commit.**

```bash
git add projector.go server.go main.go ui_other.go ui_windows.go store_test.go
git commit -m "feat: API para abrir e fechar o projetor"
```

---

### Tarefa 3: testes de interface no repositório e regra de correção de atraso

Cria a infraestrutura `e2e/` (que a PR #3 não tinha), traz para o repositório as verificações de pânico, salvamento e backup, e implementa a regra pura `correcao` com testes unitários.

**Arquivos:**
- Criar: `e2e/package.json`, `e2e/servidor.js`, `e2e/sync.test.js`, `e2e/mesa.test.js`, `web/sync.js`
- Modificar: `.gitignore`

**Interfaces:**
- Produz:
  - `iniciarDeixa(): Promise<{ url: string, dir: string, parar(): void }>` em `e2e/servidor.js`
  - `correcao(diff: number, rateAtual: number): { seek: boolean, rate: number }` em `web/sync.js` (global no navegador; `module.exports` no Node). `diff = tempoMesa − tempoProjetor`, em segundos.

- [ ] **Passo 1: infraestrutura.** `e2e/package.json`:

```json
{
  "name": "deixa-e2e",
  "private": true,
  "description": "Testes de interface do Deixa (rode no Linux, macOS ou WSL: compilam a versão sem janela)",
  "scripts": { "test": "node --test --test-concurrency=1" },
  "devDependencies": { "playwright": "1.63.0" }
}
```

Acrescente ao `.gitignore`:

```
node_modules/
```

`e2e/servidor.js`:

```js
// Compila o Deixa (versão sem janela) e sobe numa pasta temporária limpa.
const { execFileSync, spawn } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const raiz = path.join(__dirname, '..');

async function iniciarDeixa() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'deixa-e2e-'));
  const exe = path.join(dir, 'deixa');
  execFileSync('go', ['build', '-o', exe, '.'], { cwd: raiz, stdio: 'inherit' });
  const proc = spawn(exe, [], { stdio: ['ignore', 'pipe', 'inherit'], env: { ...process.env, DEIXA_SEM_NAVEGADOR: '1' } });
  const url = await new Promise((resolve, reject) => {
    let out = '';
    const timer = setTimeout(() => reject(new Error('o Deixa não iniciou')), 60000);
    proc.stdout.on('data', d => {
      out += d;
      const m = out.match(/DEIXA_URL (\S+)/);
      if (m) { clearTimeout(timer); resolve(m[1]); }
    });
    proc.on('exit', c => reject(new Error('o Deixa saiu com código ' + c)));
  });
  return { url, dir, parar() { proc.kill(); fs.rmSync(dir, { recursive: true, force: true }); } };
}

module.exports = { iniciarDeixa };
```

- [ ] **Passo 2: testes unitários que falham.** `e2e/sync.test.js`:

```js
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { correcao } = require('../web/sync.js');

test('diferença acima de 0,5 s pula direto', () => {
  assert.deepEqual(correcao(0.8, 1), { seek: true, rate: 1 });
  assert.deepEqual(correcao(-0.6, 1.05), { seek: true, rate: 1 });
});
test('atrasado acelera 5%', () => assert.deepEqual(correcao(0.2, 1), { seek: false, rate: 1.05 }));
test('adiantado desacelera 5%', () => assert.deepEqual(correcao(-0.2, 1), { seek: false, rate: 0.95 }));
test('dentro de 1 quadro (40 ms) fica normal', () => assert.deepEqual(correcao(0.03, 1), { seek: false, rate: 1 }));
test('já corrigindo continua até 10 ms', () => assert.deepEqual(correcao(0.03, 1.05), { seek: false, rate: 1.05 }));
test('chegou: volta à velocidade normal', () => assert.deepEqual(correcao(0.005, 1.05), { seek: false, rate: 1 }));
test('passou do ponto: inverte', () => assert.deepEqual(correcao(-0.03, 1.05), { seek: false, rate: 0.95 }));
```

Run: `cd e2e && node --test sync.test.js` → FAIL (`Cannot find module '../web/sync.js'`).

- [ ] **Passo 3: implemente `web/sync.js`:**

```js
'use strict';
// Regra de correção de atraso do projetor (usada por projetor.js).
// diff = tempo da mesa − tempo do projetor, em segundos.
//   |diff| > 0,5 s          -> pula direto para o tempo da mesa
//   40 ms < |diff| ≤ 0,5 s  -> 5% mais rápido/lento até ficar abaixo de 10 ms
//   |diff| ≤ 40 ms          -> velocidade normal (≈ 1 quadro, imperceptível)
function correcao(diff, rateAtual) {
  const a = Math.abs(diff);
  if (a > 0.5) return { seek: true, rate: 1 };
  const corrigindo = rateAtual !== 1;
  if (a > 0.04 || (corrigindo && a >= 0.01)) return { seek: false, rate: diff > 0 ? 1.05 : 0.95 };
  return { seek: false, rate: 1 };
}
if (typeof module === 'object') module.exports = { correcao };
```

Run: `cd e2e && node --test sync.test.js` → PASS (7 testes).

- [ ] **Passo 4: verificações da mesa no repositório.** `e2e/mesa.test.js` (traz as verificações feitas na PR #3):

```js
// Mesa: "Parar tudo", salvamento e backup.
const { test, before, after } = require('node:test');
const assert = require('node:assert/strict');
const { chromium } = require('playwright');
const { iniciarDeixa } = require('./servidor');

const sleep = ms => new Promise(r => setTimeout(r, ms));
let deixa, browser;

before(async () => {
  deixa = await iniciarDeixa();
  browser = await chromium.launch({ args: ['--autoplay-policy=no-user-gesture-required'] });
});
after(async () => { await browser?.close(); deixa?.parar(); });

// abre a mesa contando os sons de efeito iniciados e os que seguem tocando
async function abrirMesa() {
  const page = await browser.newPage({ acceptDownloads: true });
  page.erros = [];
  page.on('pageerror', e => page.erros.push(e.message));
  await page.addInitScript(() => {
    window.__started = 0; window.__live = new Set();
    const start = AudioBufferSourceNode.prototype.start, stop = AudioBufferSourceNode.prototype.stop;
    AudioBufferSourceNode.prototype.start = function (...a) {
      window.__started++; window.__live.add(this);
      this.addEventListener('ended', () => window.__live.delete(this));
      return start.apply(this, a);
    };
    AudioBufferSourceNode.prototype.stop = function (...a) { window.__live.delete(this); return stop.apply(this, a); };
  });
  await page.goto(deixa.url);
  await page.waitForFunction(() => document.querySelector('#saved').textContent.includes('Salvo'));
  await page.waitForFunction(() => fx.buffers.size >= 4, null, { timeout: 15000 });
  return page;
}

// a partir daqui os áudios demoram 1,5 s para chegar (efeito ainda carregando)
const audiosLentos = page => page.route('**/audio/**', async r => { await sleep(1500); r.continue(); });

test('Parar tudo durante o carregamento: nada começa a tocar depois', async () => {
  const page = await abrirMesa();
  await audiosLentos(page);
  const r = await page.evaluate(async () => {
    fx.buffers.clear(); window.__started = 0; window.__live = new Set();
    trigger(state.effects[0].id); stopAll();
    await new Promise(r => setTimeout(r, 2500));
    return { started: window.__started, live: window.__live.size, active: active.size };
  });
  assert.deepEqual(r, { started: 0, live: 0, active: 0 });
  assert.deepEqual(page.erros, []);
  await page.close();
});

test('duplo clique durante o carregamento: o 2º clique para', async () => {
  const page = await abrirMesa();
  await audiosLentos(page);
  const r = await page.evaluate(async () => {
    fx.buffers.clear(); window.__started = 0; window.__live = new Set();
    const id = state.effects[1].id;
    trigger(id); trigger(id);
    await new Promise(r => setTimeout(r, 2500));
    return { started: window.__started, active: active.size };
  });
  assert.deepEqual(r, { started: 0, active: 0 });
  await page.close();
});

test('efeito carregado toca e Parar tudo para', async () => {
  const page = await abrirMesa();
  const r = await page.evaluate(async () => {
    await loadBuffer(state.effects[2]); window.__started = 0; window.__live = new Set();
    await trigger(state.effects[2].id);
    const playing = active.size;
    stopAll();
    return { started: window.__started, playing, live: window.__live.size };
  });
  assert.deepEqual(r, { started: 1, playing: 1, live: 0 });
  await page.close();
});

test('efeito longo (streaming): Parar tudo com o play() pendente', async () => {
  const page = await abrirMesa();
  await audiosLentos(page);
  const r = await page.evaluate(async () => {
    const e = state.effects[3]; e.duration = 120; fx.buffers.delete(e.file);
    document.querySelector('#toast').textContent = '';
    const els = [];
    const play = HTMLMediaElement.prototype.play;
    HTMLMediaElement.prototype.play = function () { if (this !== music) els.push(this); return play.call(this); };
    trigger(e.id);
    await new Promise(r => setTimeout(r, 200));
    const pending = els.length === 1 && !!active.get(e.id);
    stopAll();
    await new Promise(r => setTimeout(r, 2500));
    HTMLMediaElement.prototype.play = play;
    return { pending, paused: els[0]?.paused, active: active.size, toast: document.querySelector('#toast').textContent };
  });
  assert.ok(r.pending && r.paused && r.active === 0 && !r.toast.includes('não pôde'), JSON.stringify(r));
  await page.close();
});

test('salvamentos em ordem: um PUT lento não sobrescreve o mais novo', async () => {
  const page = await abrirMesa();
  let n = 0;
  await page.route('**/api/project', async r => {
    if (r.request().method() === 'PUT' && n++ === 0) await sleep(1000);
    r.continue();
  });
  await page.evaluate(async () => {
    state.name = 'Antigo'; save(true);
    await new Promise(r => setTimeout(r, 100));
    state.name = 'Novo'; save(true);
    await new Promise(r => setTimeout(r, 2000));
  });
  const saved = await page.evaluate(() => fetch('/api/project').then(r => r.json()));
  assert.equal(saved.name, 'Novo');
  await page.close();
});

test('falha ao salvar deixa a alteração pendente e a fila não trava', async () => {
  const page = await abrirMesa();
  let falhar = true;
  await page.route('**/api/project', r => (r.request().method() === 'PUT' && falhar)
    ? (falhar = false, r.fulfill({ status: 500, contentType: 'application/json', body: '{"error":"disco cheio"}' }))
    : r.continue());
  const st = await page.evaluate(async () => {
    state.name = 'Falhou'; save(true);
    await new Promise(r => setTimeout(r, 300));
    return { dirty, label: document.querySelector('#saved').textContent };
  });
  assert.ok(st.dirty && st.label.includes('Falha'), JSON.stringify(st));
  await page.evaluate(async () => { save(true); await new Promise(r => setTimeout(r, 500)); });
  const saved = await page.evaluate(() => fetch('/api/project').then(r => r.json()));
  assert.equal(saved.name, 'Falhou');
  await page.close();
});

test('backup: baixa quando está íntegro e avisa qual áudio falta', async () => {
  const page = await abrirMesa();
  const downloads = [];
  page.on('download', d => downloads.push(d));
  const toast = () => page.evaluate(() => document.querySelector('#toast').textContent);
  await page.click('#backup');
  await sleep(1500);
  assert.equal(downloads.length, 1);
  assert.equal(await downloads[0].failure(), null);
  await page.evaluate(async () => { state.effects.push({ id: 'x', name: 'Sumido', file: 'naoexiste.mp3', duration: 1 }); save(true); await flush(); });
  await page.click('#backup');
  await sleep(1000);
  const t = await toast();
  assert.ok(t.includes('naoexiste.mp3') && !t.includes('Downloads'), t);
  assert.equal(downloads.length, 1);
  await page.evaluate(async () => { state.effects.pop(); save(true); await flush(); });
  await page.close();
});
```

- [ ] **Passo 5: rode.** `cd e2e && npm test` → PASS (7 unitários + 7 da mesa).

- [ ] **Passo 6: commit.**

```bash
git add .gitignore e2e/package.json e2e/servidor.js e2e/sync.test.js e2e/mesa.test.js web/sync.js
git commit -m "test: testes de interface no repositório e regra de correção de atraso"
```

---

### Tarefa 4: vídeo como cena na mesa (importação, player `<video>` e prévia)

**Arquivos:**
- Criar: `e2e/fixtures/cena.webm`, `e2e/fixtures/so-audio.webm`, `e2e/video.test.js`
- Modificar: `web/app.js`, `web/index.html`, `web/style.css`

**Interfaces:**
- Consome: `Track.video` (Tarefa 1); `iniciarDeixa` (Tarefa 3).
- Produz (globais em `app.js`, usados pela Tarefa 5):
  - `music` passa a ser o elemento `<video id="music">`
  - `let parado` (boolean) e `setParado(on)`; quando `on`, dispara o evento `'deixa-parar'` em `music`
  - `probeMedia(url): Promise<{ duration: number, hasVideo: boolean }>`
  - faixas importadas com imagem recebem `video: true`

- [ ] **Passo 1: fixtures.** Gere (ffmpeg com libvpx/libopus):

```bash
mkdir -p e2e/fixtures
ffmpeg -hide_banner -loglevel error -y -f lavfi -i testsrc=size=160x90:rate=10:duration=20 -f lavfi -i sine=frequency=440:duration=20 -c:v libvpx -b:v 50k -c:a libopus -b:a 24k -shortest e2e/fixtures/cena.webm
ffmpeg -hide_banner -loglevel error -y -f lavfi -i sine=frequency=660:duration=3 -c:a libopus -b:a 24k e2e/fixtures/so-audio.webm
ls -la e2e/fixtures
```

Expected: `cena.webm` com menos de 250 KB, `so-audio.webm` com menos de 30 KB. (WebM porque o Chromium do Playwright não tem H.264.)

- [ ] **Passo 2: testes que falham.** `e2e/video.test.js`:

```js
// Vídeo como cena da sequência: importação, prévia e tela preta/quadro parado.
const { test, before, after } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');
const { iniciarDeixa } = require('./servidor');

const fixture = n => path.join(__dirname, 'fixtures', n);
let deixa, browser, page;

before(async () => {
  deixa = await iniciarDeixa();
  browser = await chromium.launch({ args: ['--autoplay-policy=no-user-gesture-required'] });
  page = await browser.newPage();
  page.erros = [];
  page.on('pageerror', e => page.erros.push(e.message));
  await page.goto(deixa.url);
  await page.waitForFunction(() => document.querySelector('#saved').textContent.includes('Salvo'));
});
after(async () => { await browser?.close(); deixa?.parar(); });

async function importar(arquivo) {
  const n = await page.evaluate(() => state.tracks.length);
  await page.setInputFiles('#tracks', arquivo);
  await page.waitForFunction(k => state.tracks.length === k + 1, n, { timeout: 30000 });
  return n;
}
const player = () => page.evaluate(() => ({
  isVideo: document.querySelector('.player').classList.contains('is-video'),
  parado: document.querySelector('.player').classList.contains('parado'),
  telaVisivel: getComputedStyle(document.querySelector('.screen')).display !== 'none',
  discoVisivel: getComputedStyle(document.querySelector('.record')).display !== 'none',
  imagem: getComputedStyle(music).visibility !== 'hidden',
  selo: document.querySelector('#playState').textContent,
}));

test('vídeo com imagem vira cena de vídeo, com prévia no lugar do disco', async () => {
  const i = await importar(fixture('cena.webm'));
  const t = await page.evaluate(k => state.tracks[k], i);
  assert.equal(t.video, true);
  assert.ok(t.duration > 19 && t.duration < 21, 'duração ' + t.duration);
  await page.evaluate(k => select(k), i);
  let p = await player();
  assert.ok(p.isVideo && p.telaVisivel && !p.discoVisivel, JSON.stringify(p));
  assert.ok(p.parado && !p.imagem, 'preta antes do play');
  assert.ok(await page.isVisible('.track.selected .kind'), 'ícone de vídeo na lista');
  await page.evaluate(async () => { await flush(); });
  const salvo = await page.evaluate(k => fetch('/api/project').then(r => r.json()).then(p => p.tracks[k]), i);
  assert.equal(salvo.video, true);
});

test('play mostra a imagem, pause congela e Parar deixa preto', async () => {
  await page.evaluate(() => toggle());
  await page.waitForFunction(() => music.currentTime > 0.5);
  let p = await player();
  assert.ok(!p.parado && p.imagem && p.selo === 'VÍDEO EM CENA', JSON.stringify(p));
  await page.evaluate(() => music.pause());
  p = await player();
  assert.ok(!p.parado && p.imagem, 'quadro parado no pause');
  await page.evaluate(() => stopMusic());
  p = await player();
  assert.ok(p.parado && !p.imagem, 'preta após Parar');
});

test('arquivo de vídeo sem imagem entra como música e avisa', async () => {
  const i = await importar({ name: 'sem-imagem.mp4', mimeType: 'video/mp4', buffer: fs.readFileSync(fixture('so-audio.webm')) });
  const t = await page.evaluate(k => state.tracks[k], i);
  assert.equal(t.video, undefined);
  await page.waitForFunction(() => document.querySelector('#toast').textContent.includes('«sem-imagem.mp4» entrou só como áudio'));
  await page.evaluate(k => select(k), i);
  const p = await player();
  assert.ok(!p.isVideo && !p.telaVisivel && p.discoVisivel, JSON.stringify(p));
  assert.deepEqual(page.erros, []);
});
```

Run: `cd e2e && node --test video.test.js` → FAIL (`t.video` é `undefined` no 1º teste).

- [ ] **Passo 3: HTML.** Em `web/index.html` (edições exatas de texto):
  - `＋ Músicas<input type="file" id="tracks"` → `＋ Músicas e vídeos<input type="file" id="tracks"`
  - `↓ Arraste seus arquivos de áudio para esta área<div>MP3, WAV, WMA, AIFF, M4A, FLAC, OGG e outros · formatos incomuns são convertidos automaticamente</div>` → `↓ Arraste músicas e vídeos para esta área<div>Áudio: MP3, WAV, WMA, AIFF, M4A, FLAC, OGG e outros · Vídeo: MP4 (H.264) e WebM</div>`
  - `<div class="record"><div class="record-label">d<span>●</span></div></div>` → `<div class="record"><div class="record-label">d<span>●</span></div></div><div class="screen"><video id="music" preload="auto" playsinline></video></div>`

- [ ] **Passo 4: CSS.** Acrescente ao fim de `web/style.css`:

```css
.screen{display:none;aspect-ratio:16/9;background:#000;border:1px solid #343b32;border-radius:8px;margin:23px 0 19px;overflow:hidden}.screen video{width:100%;height:100%;object-fit:contain;display:block}.player.is-video .record{display:none}.player.is-video .screen{display:block}.player.parado .screen video{visibility:hidden}.track .kind{color:var(--lime);font-size:11px}
```

- [ ] **Passo 5: `app.js` — player.** Troque:

```js
const music = new Audio();
music.preload = 'auto';
```

por:

```js
const music = $('#music'); // <video>: toca músicas e vídeos; nas cenas de vídeo é a prévia
// "parado": antes do play, depois do fim ou de Parar — a imagem fica preta
// (no pause, não: o quadro fica parado). O evento avisa o projetor.
let parado = true;
function setParado(on) {
  parado = on;
  $('.player').classList.toggle('parado', on);
  if (on) music.dispatchEvent(new Event('deixa-parar'));
}
```

No fim de `select(i)`, troque:

```js
  $('#seek').value = 0;
  $('#elapsed').textContent = '00:00';
  renderTracks();
```

por:

```js
  $('#seek').value = 0;
  $('#elapsed').textContent = '00:00';
  $('.player').classList.toggle('is-video', !!t?.video);
  setParado(true);
  renderTracks();
```

Em `updatePlay`, troque `playing ? 'MÚSICA EM CENA' :` por `playing ? (state.tracks[selected]?.video ? 'VÍDEO EM CENA' : 'MÚSICA EM CENA') :`.

Em `stopMusic`, troque:

```js
function stopMusic() {
  music.pause();
```

por:

```js
function stopMusic() {
  setParado(true);
  music.pause();
```

Troque `music.onplay = () => { startTicker(); updatePlay(); };` por `music.onplay = () => { setParado(false); startTicker(); updatePlay(); };` e, em `music.onended`, troque:

```js
music.onended = () => {
  stopTicker();
```

por:

```js
music.onended = () => {
  setParado(true);
  stopTicker();
```

- [ ] **Passo 6: `app.js` — importação.** Logo abaixo da linha `const NOT_AUDIO = ...`, acrescente:

```js
// extensões de vídeo: se o arquivo terminar sem imagem, avisamos o operador
const VIDEO_EXT = /\.(mp4|m4v|mov|avi|wmv|mkv|mpe?g|flv|3gp)$/i;
```

Substitua a função `probeDuration` inteira por:

```js
// Lê duração e se há imagem (vídeo) usando um <video> fora da tela.
function probeMedia(url) {
  return new Promise((resolve, reject) => {
    const a = document.createElement('video');
    let timer;
    const done = () => { clearTimeout(timer); a.removeAttribute('src'); a.load(); };
    const ok = d => { const hasVideo = a.videoWidth > 0; done(); resolve({ duration: d, hasVideo }); };
    a.preload = 'metadata';
    a.muted = true;
    a.onloadedmetadata = () => {
      const n = a.duration;
      if (Number.isFinite(n) && n > 0) return ok(n);
      // alguns arquivos (MP3 sem cabeçalho, WebM) só informam a duração no fim
      a.ondurationchange = () => { if (Number.isFinite(a.duration) && a.duration > 0) ok(a.duration); };
      a.currentTime = 1e9;
    };
    a.onerror = () => { done(); reject(Error('o player não abre este formato')); };
    timer = setTimeout(() => { done(); reject(Error('tempo esgotado ao ler o áudio')); }, 20000);
    a.src = url;
  });
}
```

Em `finalizeImport`, troque `return { file: res.file, duration: await probeDuration(audioURL(res.file)), converted: res.converted };` por `return { file: res.file, ...await probeMedia(audioURL(res.file)), converted: res.converted };` e `return { file: conv.file, duration: await probeDuration(audioURL(conv.file)), converted: true };` por `return { file: conv.file, ...await probeMedia(audioURL(conv.file)), converted: true };`.

Em `importSources`: troque `const failed = [];` por `const failed = [], semImagem = [];`; troque

```js
        else { state.tracks.push({ ...item, cues: [] }); if (firstNew < 0) firstNew = state.tracks.length - 1; }
```

por

```js
        else {
          state.tracks.push({ ...item, ...(res.hasVideo ? { video: true } : {}), cues: [] });
          if (firstNew < 0) firstNew = state.tracks.length - 1;
          if (!res.hasVideo && VIDEO_EXT.test(src.name)) semImagem.push(src.name);
        }
```

e troque a linha final do toast

```js
    toast(`${ok} ${what}${conv}.` + (failed.length ? ` Não foi possível importar: ${failed.join('; ')}` : ''), failed.length ? 12000 : 4000);
```

por

```js
    const avisos = semImagem.map(n => ` «${n}» entrou só como áudio. Para ver a imagem, exporte em MP4 (H.264).`).join('');
    toast(`${ok} ${what}${conv}.` + avisos + (failed.length ? ` Não foi possível importar: ${failed.join('; ')}` : ''), failed.length || avisos ? 12000 : 4000);
```

- [ ] **Passo 7: `app.js` — ícone na lista.** Em `renderTracks`, no `row.innerHTML`, troque `<span class="num">${pad2(i + 1)}</span>` por `<span class="num">${pad2(i + 1)}</span>${t.video ? '<span class="kind" title="Vídeo">▭</span>' : ''}`.

- [ ] **Passo 8: rode.** `cd e2e && npm test` → PASS (unitários + mesa + vídeo). As verificações da mesa (Tarefa 3) precisam continuar passando: o `music` agora é `<video>`.

- [ ] **Passo 9: commit.**

```bash
git add web/app.js web/index.html web/style.css e2e/video.test.js e2e/fixtures/cena.webm e2e/fixtures/so-audio.webm
git commit -m "feat: vídeo como cena da sequência, com prévia na mesa"
```

---

### Tarefa 5: projetor — página, sincronia e botão

**Arquivos:**
- Criar: `web/projetor.html`, `web/projetor.js`, `web/projetor-mesa.js`, `e2e/projetor.test.js`
- Modificar: `web/index.html` (botão, indicador, script), `web/style.css`

**Interfaces:**
- Consome: `music`, `parado`, evento `'deixa-parar'`, `state`, `selected`, `api`, `toast`, `$` (Tarefa 4 / `app.js`); `correcao` (Tarefa 3); `/api/projector` (Tarefa 2).
- Produz:
  - Canal `BroadcastChannel('deixa-projetor')` com mensagens `{tipo:'cena', file, video}`, `{tipo:'play', t}`, `{tipo:'pause', t}`, `{tipo:'seek', t}`, `{tipo:'parar'}`, `{tipo:'tempo', t, tocando}` (mesa → projetor) e `{tipo:'oi'}` (projetor → mesa).
  - `window.projectorChanged(open: boolean)` na mesa (chamado pelo Go na Tarefa 6).
  - `window.__diferenca` no projetor (última diferença medida; usada nos testes).

- [ ] **Passo 1: testes que falham.** `e2e/projetor.test.js`:

```js
// Mesa -> projetor: cena, play/pause/parar, correção de atraso e entrada no meio.
const { test, before, after } = require('node:test');
const assert = require('node:assert/strict');
const path = require('node:path');
const { chromium } = require('playwright');
const { iniciarDeixa } = require('./servidor');

let deixa, browser, ctx, mesa, proj, iVideo, iMusica;

before(async () => {
  deixa = await iniciarDeixa();
  browser = await chromium.launch({ args: ['--autoplay-policy=no-user-gesture-required'] });
  ctx = await browser.newContext();
  mesa = await ctx.newPage();
  await mesa.goto(deixa.url);
  await mesa.waitForFunction(() => document.querySelector('#saved').textContent.includes('Salvo'));
  for (const f of ['cena.webm', 'so-audio.webm']) {
    const n = await mesa.evaluate(() => state.tracks.length);
    await mesa.setInputFiles('#tracks', path.join(__dirname, 'fixtures', f));
    await mesa.waitForFunction(k => state.tracks.length === k + 1, n, { timeout: 30000 });
  }
  [iVideo, iMusica] = await mesa.evaluate(() => [state.tracks.findIndex(t => t.video), state.tracks.findIndex(t => !t.video)]);
  await mesa.evaluate(k => select(k), iVideo);
  proj = await abrirProjetor();
});
after(async () => { await browser?.close(); deixa?.parar(); });

async function abrirProjetor() {
  const p = await ctx.newPage();
  await p.goto(deixa.url + 'projetor.html');
  return p;
}
const tela = p => p.evaluate(() => {
  const v = document.querySelector('#tela');
  return { t: v.currentTime, paused: v.paused, muted: v.muted, preto: getComputedStyle(v).visibility === 'hidden', src: v.getAttribute('src') || '' };
});
const ate = (p, fn, arg, timeout = 5000) => p.waitForFunction(fn, arg, { timeout });

test('projetor recebe a cena de vídeo, mudo e preto antes do play', async () => {
  await ate(proj, () => (document.querySelector('#tela').getAttribute('src') || '').includes('/audio/'));
  const s = await tela(proj);
  assert.ok(s.muted && s.preto && s.paused, JSON.stringify(s));
});

test('play, pause (quadro parado) e Parar (preto) espelham no projetor', async () => {
  await mesa.evaluate(() => toggle());
  await ate(proj, () => { const v = document.querySelector('#tela'); return !v.paused && getComputedStyle(v).visibility !== 'hidden'; });
  await mesa.evaluate(() => music.pause());
  await ate(proj, () => document.querySelector('#tela').paused);
  assert.equal((await tela(proj)).preto, false, 'pause mantém o quadro');
  await mesa.evaluate(() => stopMusic());
  await ate(proj, () => getComputedStyle(document.querySelector('#tela')).visibility === 'hidden');
});

test('atraso pequeno é corrigido devagar e o grande com um pulo', async () => {
  await mesa.evaluate(() => toggle());
  await ate(proj, () => !document.querySelector('#tela').paused);
  await proj.evaluate(() => { document.querySelector('#tela').currentTime += 0.2; });
  await ate(proj, () => window.__diferenca !== null && Math.abs(window.__diferenca) < 0.04 && document.querySelector('#tela').playbackRate === 1, null, 12000);
  await proj.evaluate(() => { document.querySelector('#tela').currentTime += 1.5; });
  await ate(proj, () => Math.abs(window.__diferenca) < 0.1, null, 3000);
});

test('projetor aberto no meio da cena entra no ponto certo', async () => {
  const tarde = await abrirProjetor();
  await ate(tarde, () => { const v = document.querySelector('#tela'); return !v.paused && v.currentTime > 0; }, null, 8000);
  const [tm, tp] = [await mesa.evaluate(() => music.currentTime), (await tela(tarde)).t];
  assert.ok(Math.abs(tm - tp) < 0.3, `mesa ${tm} projetor ${tp}`);
  await tarde.close();
});

test('cena de música deixa o projetor preto', async () => {
  await mesa.evaluate(k => { select(k); toggle(); }, iMusica);
  await ate(proj, () => { const v = document.querySelector('#tela'); return !v.getAttribute('src') && getComputedStyle(v).visibility === 'hidden'; });
  await mesa.evaluate(() => stopMusic());
});

test('botão Projetor alterna o indicador e a janela', async () => {
  await mesa.click('#projNav');
  await ate(mesa, () => document.querySelector('#projState').textContent.includes('PROJETOR LIGADO'));
  assert.deepEqual(await mesa.evaluate(() => api('GET', '/api/projector')), { open: true });
  await mesa.click('#projNav');
  await ate(mesa, () => document.querySelector('#projState').textContent.includes('PROJETOR DESLIGADO'));
  await mesa.evaluate(() => projectorChanged(true));
  assert.ok((await mesa.textContent('#projState')).includes('LIGADO'));
  await mesa.evaluate(() => projectorChanged(false));
});

test('sem pulso da mesa por 2 s: projetor congela o quadro, não fica preto', async () => {
  await mesa.evaluate(k => { select(k); toggle(); }, iVideo);
  await ate(proj, () => !document.querySelector('#tela').paused);
  await mesa.close();
  await ate(proj, () => document.querySelector('#tela').paused, null, 4000);
  assert.equal((await tela(proj)).preto, false);
});
```

Run: `cd e2e && node --test projetor.test.js` → FAIL (`projetor.html` não existe: o 1º teste estoura o tempo).

- [ ] **Passo 2: `web/projetor.html`:**

```html
<!doctype html><html lang="pt-BR"><head><meta charset="utf-8"><title>Deixa — Projetor</title>
<style>html,body{margin:0;height:100%;background:#000;overflow:hidden;cursor:none}video{width:100%;height:100%;object-fit:contain;background:#000;visibility:hidden;display:block}</style>
</head><body><video id="tela" muted playsinline preload="auto"></video>
<script src="sync.js"></script><script src="projetor.js"></script></body></html>
```

- [ ] **Passo 3: `web/projetor.js`:**

```js
'use strict';
// Saída do projetor: segue a mesa pelo canal 'deixa-projetor'. Sempre mudo;
// o som sai da mesa. Preto antes do play, após o fim e após Parar; no pause,
// o quadro fica parado.
const v = document.getElementById('tela');
const canal = new BroadcastChannel('deixa-projetor');
let arquivo = '', tocando = false, ultimoPulso = 0;
window.__diferenca = null;
v.muted = true;

const preto = on => { v.style.visibility = on ? 'hidden' : 'visible'; };
const irPara = t => { if (Math.abs(v.currentTime - t) > 0.01) v.currentTime = t; };

function cena(m) {
  tocando = false;
  v.pause();
  v.playbackRate = 1;
  preto(true);
  if (!m.video || !m.file) {
    arquivo = '';
    v.removeAttribute('src');
    v.load();
    return;
  }
  if (m.file !== arquivo) {
    arquivo = m.file;
    v.src = '/audio/' + encodeURIComponent(m.file);
  }
}

function pulso(m) {
  ultimoPulso = performance.now();
  if (!arquivo || !m.tocando || v.paused) return;
  const diff = m.t - v.currentTime;
  window.__diferenca = diff;
  const c = correcao(diff, v.playbackRate);
  if (c.seek) v.currentTime = m.t;
  v.playbackRate = c.rate;
}

canal.onmessage = ({ data: m }) => {
  switch (m.tipo) {
    case 'cena': cena(m); break;
    case 'play':
      if (!arquivo) return;
      tocando = true;
      ultimoPulso = performance.now();
      irPara(m.t);
      v.playbackRate = 1;
      preto(false);
      v.play().catch(() => { });
      break;
    case 'pause':
      tocando = false;
      if (!arquivo) return;
      v.pause();
      irPara(m.t);
      preto(false);
      break;
    case 'seek': if (arquivo) irPara(m.t); break;
    case 'parar': tocando = false; v.pause(); preto(true); break;
    case 'tempo': pulso(m); break;
  }
};

// a mesa sumiu (travou ou fechou): congela no último quadro, sem piscar preto
setInterval(() => {
  if (tocando && performance.now() - ultimoPulso > 2000) { tocando = false; v.pause(); }
}, 500);

canal.postMessage({ tipo: 'oi' });
```

- [ ] **Passo 4: `web/projetor-mesa.js`:**

```js
'use strict';
// Mesa -> projetor: espelha o player no canal 'deixa-projetor' e controla o
// botão "Projetor" (a janela é aberta pelo servidor). Depende de app.js.
(() => {
  const canal = new BroadcastChannel('deixa-projetor');
  const enviar = m => canal.postMessage(m);
  const cena = () => {
    const t = state.tracks[selected];
    enviar({ tipo: 'cena', file: t?.file || '', video: !!t?.video });
  };

  music.addEventListener('deixa-parar', () => { cena(); enviar({ tipo: 'parar' }); });
  music.addEventListener('play', () => enviar({ tipo: 'play', t: music.currentTime }));
  music.addEventListener('pause', () => { if (!parado) enviar({ tipo: 'pause', t: music.currentTime }); });
  music.addEventListener('seeked', () => { if (!parado) enviar({ tipo: 'seek', t: music.currentTime }); });
  setInterval(() => { if (!parado) enviar({ tipo: 'tempo', t: music.currentTime, tocando: !music.paused }); }, 250);

  // projetor recém-aberto pede o estado atual
  canal.onmessage = ({ data: m }) => {
    if (m.tipo !== 'oi') return;
    cena();
    if (!parado) enviar({ tipo: music.paused ? 'pause' : 'play', t: music.currentTime });
  };

  let aberto = false;
  function mostrar(on) {
    aberto = on;
    $('#projNav').classList.toggle('active', on);
    $('.player').classList.toggle('proj-on', on);
    $('#projState').textContent = on ? '● PROJETOR LIGADO' : '○ PROJETOR DESLIGADO';
    try { localStorage.setItem('deixa-projetor', on ? '1' : '0'); } catch { }
  }
  async function abrir(on) {
    try { mostrar((await api('POST', '/api/projector', JSON.stringify({ open: on }))).open); }
    catch (e) { toast('Não foi possível abrir o projetor: ' + e.message); mostrar(false); }
  }
  $('#projNav').onclick = () => abrir(!aberto);
  window.projectorChanged = on => mostrar(!!on); // o Go avisa quando a janela fecha por fora
  setInterval(async () => {
    try { const r = await api('GET', '/api/projector'); if (r.open !== aberto) mostrar(r.open); } catch { }
  }, 5000);
  try { if (localStorage.getItem('deixa-projetor') === '1') abrir(true); } catch { }
})();
```

- [ ] **Passo 5: HTML e CSS.** Em `web/index.html`:
  - `<button class="nav" id="guide">` → `<button class="nav" id="projNav">▭ <span>Projetor</span></button><button class="nav" id="guide">`
  - `<span id="playState">PRONTO PARA ENTRAR EM CENA</span></div>` → `<span id="playState">PRONTO PARA ENTRAR EM CENA</span><span id="projState" class="proj-state">○ PROJETOR DESLIGADO</span></div>`
  - `<script src="app.js"></script>` → `<script src="app.js"></script><script src="projetor-mesa.js"></script>`

Acrescente ao fim de `web/style.css`:

```css
.proj-state{margin-left:12px;color:#858b92}.proj-on .proj-state{color:var(--lime)}
```

- [ ] **Passo 6: rode.** `cd e2e && npm test` → PASS (todos os arquivos).

- [ ] **Passo 7: commit.**

```bash
git add web/projetor.html web/projetor.js web/projetor-mesa.js web/index.html web/style.css e2e/projetor.test.js
git commit -m "feat: saída do projetor sincronizada com a mesa"
```

---

### Tarefa 6: janela nativa do projetor no Windows

Só compila neste contêiner; o comportamento é validado pelo checklist manual (Tarefa 7). A regra de escolha do monitor é pura e testada no Linux.

**Arquivos:**
- Modificar: `projector.go` (tipos `rect`, `monitor`, `pickProjectorRect`), `ui_windows.go` (`webviewDataPath`, remover o `newProjector` provisório)
- Criar: `projector_windows.go`
- Testes: `store_test.go`

**Interfaces:**
- Consome: `uiView`, `uiMu`, `user32`, `procShowWindow`, `procSetForeground` (de `ui_windows.go`); `browserProjector` (Tarefa 2).
- Produz: `type rect struct{ X, Y, W, H int }`, `type monitor struct{ Area rect; Primary bool }`, `func pickProjectorRect(ms []monitor) (rect, bool)`; `newProjector` do Windows devolvendo `*winProjector`.

- [ ] **Passo 1: testes que falham.** Acrescente a `store_test.go`:

```go
func TestPickProjectorRect(t *testing.T) {
	prim := monitor{Area: rect{0, 0, 1920, 1080}, Primary: true}
	cases := []struct {
		name string
		ms   []monitor
		want rect
		full bool
	}{
		{"projetor à direita", []monitor{prim, {Area: rect{1920, 0, 1280, 720}}}, rect{1920, 0, 1280, 720}, true},
		{"projetor à esquerda", []monitor{{Area: rect{-1024, 0, 1024, 768}}, prim}, rect{-1024, 0, 1024, 768}, true},
		{"um monitor só", []monitor{prim}, rect{480, 270, 960, 540}, false},
		{"tela pequena", []monitor{{Area: rect{0, 0, 800, 600}, Primary: true}}, rect{0, 30, 800, 540}, false},
		{"nenhum monitor", nil, rect{480, 270, 960, 540}, false},
	}
	for _, c := range cases {
		r, full := pickProjectorRect(c.ms)
		if r != c.want || full != c.full {
			t.Errorf("%s: %+v full=%v, esperava %+v full=%v", c.name, r, full, c.want, c.full)
		}
	}
}
```

Run: `go test -run PickProjector ./...` → FAIL (`undefined: monitor`).

- [ ] **Passo 2: implemente em `projector.go`:**

```go
type rect struct{ X, Y, W, H int }

type monitor struct {
	Area    rect
	Primary bool
}

// pickProjectorRect escolhe onde abrir o projetor: tela cheia no primeiro
// monitor que não é o principal; com um monitor só, janela 960×540 centrada
// (para ensaiar no notebook).
func pickProjectorRect(ms []monitor) (rect, bool) {
	for _, m := range ms {
		if !m.Primary {
			return m.Area, true
		}
	}
	area := rect{0, 0, 1920, 1080}
	for _, m := range ms {
		if m.Primary {
			area = m.Area
		}
	}
	w, h := min(960, area.W), min(540, area.H)
	return rect{area.X + (area.W-w)/2, area.Y + (area.H-h)/2, w, h}, false
}
```

Run: `go test -run PickProjector ./...` → PASS.

- [ ] **Passo 3: `ui_windows.go`.** Extraia o caminho de dados do WebView2 (as duas janelas precisam do **mesmo** para dividir o navegador e o `BroadcastChannel`) e remova o `newProjector` provisório da Tarefa 2:

```go
func webviewDataPath() string {
	if c, err := os.UserCacheDir(); err == nil {
		return filepath.Join(c, "Deixa", "WebView2")
	}
	return ""
}
```

Em `runUI`, troque o bloco `dataPath := "" ... if c, err := os.UserCacheDir() ...` e o `DataPath: dataPath,` por `DataPath: webviewDataPath(),`.

- [ ] **Passo 4: crie `projector_windows.go`:**

```go
//go:build windows

package main

// Janela do projetor: 2ª janela WebView2, sem bordas, em tela cheia no 2º
// monitor. Cuidados do go-webview2:
//   - todas as janelas dividem o laço de mensagens da thread da interface e o
//     WM_DESTROY de qualquer uma encerra o app: a janela nunca é destruída;
//     fechar (Alt+F4) só a esconde;
//   - o Dispatch de uma 2ª janela não é processado: tudo passa pelo Dispatch
//     da janela principal;
//   - criar a janela roda um laço interno (Embed) que pode consumir avisos de
//     Dispatch: depois de criar, enviamos um Dispatch vazio para destravar a fila.

import (
	"errors"
	"sync"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

var (
	procEnumDisplayMonitors = user32.NewProc("EnumDisplayMonitors")
	procGetMonitorInfo      = user32.NewProc("GetMonitorInfoW")
	procSetWindowLongPtr    = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProc      = user32.NewProc("CallWindowProcW")
	procSetWindowPos        = user32.NewProc("SetWindowPos")
)

const (
	gwlpWndProc        = ^uintptr(3)  // GWLP_WNDPROC (-4)
	gwlStyle           = ^uintptr(15) // GWL_STYLE (-16)
	gwlExStyle         = ^uintptr(19) // GWL_EXSTYLE (-20)
	hwndTopmost        = ^uintptr(0)  // HWND_TOPMOST (-1)
	hwndNoTopmost      = ^uintptr(1)  // HWND_NOTOPMOST (-2)
	wsPopup            = 0x80000000
	wsVisible          = 0x10000000
	wsOverlappedWindow = 0x00CF0000
	wsExNoActivate     = 0x08000000
	wmClose            = 0x0010
	swHide             = 0
	swpNoActivate      = 0x0010
	swpFrameChanged    = 0x0020
	swpShowWindow      = 0x0040
)

type winProjector struct {
	url      string
	fallback browserProjector // sem WebView2: abre no navegador
	mu       sync.Mutex
	open     bool
	view     webview2.WebView // só usado na thread da interface
	hwnd     uintptr
	origProc uintptr
}

var theProjector *winProjector

func newProjector(url string) projectorWindow {
	theProjector = &winProjector{url: url, fallback: browserProjector{url: url}}
	return theProjector
}

func (p *winProjector) IsOpen() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.open
}

func (p *winProjector) setOpen(on bool) {
	p.mu.Lock()
	p.open = on
	p.mu.Unlock()
}

func mainView() webview2.WebView {
	uiMu.Lock()
	defer uiMu.Unlock()
	return uiView
}

func (p *winProjector) SetOpen(open bool) error {
	main := mainView()
	if main == nil { // WebView2 ausente: a mesa já está no navegador
		err := p.fallback.SetOpen(open)
		p.setOpen(open && err == nil)
		return err
	}
	done := make(chan error, 1)
	main.Dispatch(func() { done <- p.setOpenUI(main, open) })
	select {
	case err := <-done:
		return err
	case <-time.After(15 * time.Second):
		return errors.New("a janela do projetor não respondeu")
	}
}

// setOpenUI roda na thread da interface.
func (p *winProjector) setOpenUI(main webview2.WebView, open bool) error {
	if !open {
		p.hide()
		return nil
	}
	if p.view == nil {
		v := webview2.NewWithOptions(webview2.WebViewOptions{
			DataPath:      webviewDataPath(),
			WindowOptions: webview2.WindowOptions{Title: "Deixa — Projetor", Width: 960, Height: 540, IconId: 1},
		})
		main.Dispatch(func() {}) // destrava avisos consumidos pelo laço interno do Embed
		if v == nil {
			return errors.New("o WebView2 não criou a janela do projetor")
		}
		p.view, p.hwnd = v, uintptr(v.Window())
		p.origProc, _, _ = procSetWindowLongPtr.Call(p.hwnd, gwlpWndProc, projWndProc)
		procSetWindowLongPtr.Call(p.hwnd, gwlExStyle, wsExNoActivate)
	}
	r, full := pickProjectorRect(listMonitors())
	style, after := uintptr(wsOverlappedWindow|wsVisible), hwndNoTopmost
	if full {
		style, after = wsPopup|wsVisible, hwndTopmost
	}
	procSetWindowLongPtr.Call(p.hwnd, gwlStyle, style)
	procSetWindowPos.Call(p.hwnd, after, uintptr(r.X), uintptr(r.Y), uintptr(r.W), uintptr(r.H),
		swpFrameChanged|swpShowWindow|swpNoActivate)
	p.view.Navigate(p.url) // recarrega: o projetor pede o estado atual à mesa
	procSetForeground.Call(uintptr(main.Window())) // atalhos continuam na mesa
	p.setOpen(true)
	return nil
}

func (p *winProjector) hide() {
	if p.hwnd != 0 {
		procShowWindow.Call(p.hwnd, swHide)
		p.view.Navigate("about:blank") // libera o decodificador de vídeo
	}
	p.setOpen(false)
}

// projWndProc intercepta o fechamento (Alt+F4): esconde em vez de destruir e
// avisa a mesa. O resto vai para o procedimento original do go-webview2.
var projWndProc = windows.NewCallback(func(hwnd, msg, wp, lp uintptr) uintptr {
	p := theProjector
	if msg == wmClose && p != nil {
		p.hide()
		if main := mainView(); main != nil {
			main.Eval("window.projectorChanged && projectorChanged(false)")
		}
		return 0
	}
	r, _, _ := procCallWindowProc.Call(p.origProc, hwnd, msg, wp, lp)
	return r
})

type monitorInfo struct {
	cbSize        uint32
	monitor, work struct{ left, top, right, bottom int32 }
	flags         uint32
}

var monitorsFound []monitor

// criado uma vez: o Windows limita quantos callbacks um processo pode criar
var monitorEnumProc = windows.NewCallback(func(h, hdc, lprc, data uintptr) uintptr {
	mi := monitorInfo{cbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
	if r, _, _ := procGetMonitorInfo.Call(h, uintptr(unsafe.Pointer(&mi))); r != 0 {
		m := mi.monitor
		monitorsFound = append(monitorsFound, monitor{
			Area:    rect{int(m.left), int(m.top), int(m.right - m.left), int(m.bottom - m.top)},
			Primary: mi.flags&1 != 0, // MONITORINFOF_PRIMARY
		})
	}
	return 1
})

// listMonitors roda na thread da interface (coordenadas físicas: o app é
// per-monitor DPI aware pelo manifesto).
func listMonitors() []monitor {
	monitorsFound = nil
	procEnumDisplayMonitors.Call(0, 0, monitorEnumProc, 0)
	return monitorsFound
}
```

- [ ] **Passo 5: rode.** `gofmt -l . && go vet ./... && go test ./...` → PASS. `GOOS=windows go vet ./...` → só os 3 avisos antigos de `mf_windows.go` (os `unsafe.Pointer` deste arquivo vêm de `&mi`, que não gera aviso; se o vet apontar algo **novo**, corrija antes de seguir). `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o /tmp/Exulte.exe .` → OK.

- [ ] **Passo 6: commit.**

```bash
git add projector.go projector_windows.go ui_windows.go store_test.go
git commit -m "feat: janela do projetor no 2º monitor (Windows)"
```

---

### Tarefa 7: guia, LEIA-ME e checklist manual

**Arquivos:**
- Modificar: `web/index.html` (guia do espetáculo), `LEIA-ME.md`

- [ ] **Passo 1: guia.** Em `web/index.html`, troque o parágrafo `<p>3. Selecione uma faixa e adicione deixas: efeitos ou pausas em mm:ss.</p>` por:

```html
<p>3. Selecione uma faixa e adicione deixas: efeitos ou pausas em mm:ss.</p><p><b>Vídeos:</b> importe MP4 (H.264) ou WebM como uma música — o vídeo vira uma cena da sequência, com prévia na mesa. Ligue um projetor ou segundo monitor e clique em <b>Projetor</b>: a imagem abre em tela cheia nele, sem som (o som sai pela mesa). A tela fica preta antes do play e depois de Parar; no pause, o quadro fica parado. Outros formatos de vídeo entram só como áudio: exporte em MP4 (H.264) para ver a imagem.</p>
```

- [ ] **Passo 2: LEIA-ME.** Acrescente ao fim de `LEIA-ME.md`:

```markdown

Vídeo: projector.go / projector_windows.go (janela do projetor no 2º monitor),
web/projetor.html + projetor.js (saída que segue a mesa), web/projetor-mesa.js
(lado da mesa) e web/sync.js (correção de atraso).

Testes: `go test ./...` e, para a interface, `cd e2e && npm install && npm test`
(Linux, macOS ou WSL: compilam a versão sem janela; precisam de Go e Node).
```

- [ ] **Passo 3: verificação final.** `gofmt -l . && go vet ./... && go test -race ./...`; `GOOS=windows go build`; `cd e2e && npm test` → tudo PASS.

- [ ] **Passo 4: commit.**

```bash
git add web/index.html LEIA-ME.md
git commit -m "docs: guia e LEIA-ME com vídeo e projetor"
```

- [ ] **Passo 5: checklist manual para a PR (Windows real).** Copie para a descrição da PR:

```markdown
## Validação manual no Windows
- [ ] Importar um MP4 (H.264) de celular: vira cena de vídeo, com prévia na mesa
- [ ] Importar um MP4 HEVC ou um MOV: entra só como áudio, com o aviso
- [ ] Com um monitor só: "Projetor" abre janela 960×540; com 2º monitor/projetor: tela cheia nele, sem bordas
- [ ] Depois de abrir o projetor, Espaço e Esc continuam funcionando na mesa (foco não foi roubado)
- [ ] Sincronia: num vídeo com fala, som (mesa) e imagem (projetor) batem
- [ ] Pause congela o quadro; Parar e fim do vídeo deixam preto; cena de música deixa preto
- [ ] Alt+F4 na janela do projetor: ela some, o app continua aberto e o indicador mostra "○ PROJETOR DESLIGADO"
- [ ] Reabrir o projetor no meio do vídeo: entra no ponto certo
- [ ] Desconectar o monitor do projetor durante a reprodução: o som continua; a mesa não trava
- [ ] Fechar e abrir o Deixa com o projetor ligado: ele reabre sozinho
```
