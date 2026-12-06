# Vídeo no espetáculo — design

Data: 2026-12-06 · Status: aprovado em conversa, aguardando revisão do documento

## Objetivo

Permitir que uma cena da sequência seja um **vídeo**: a imagem aparece em tela
cheia num projetor (2º monitor) e numa prévia na mesa; o som do vídeo passa
pela mesa como o de uma música (volume, equalizador, deixas, "Parar tudo").

## Decisões

| Tema | Decisão |
|---|---|
| Onde aparece | Projetor em tela cheia **e** prévia na mesa |
| Papel do vídeo | É uma **cena da sequência** (no lugar de uma música) |
| Tela sem vídeo | **Preta**; no **pause** o quadro fica parado |
| Formatos | Só **MP4 (H.264) e WebM**; outros entram só como áudio, com aviso |
| Abrir o projetor | Botão **"Projetor"**; abre no 2º monitor; com uma tela só, janela comum |
| Arquitetura | Duas janelas nativas; **a mesa manda no tempo**, o projetor segue mudo |

Vídeos costumam ser visuais com trilha, mas podem ter fala: a sincronia alvo é
de até 40 ms (~1 quadro) entre som (mesa) e imagem (projetor).

## Fora do escopo

Vídeo de fundo junto com música, imagem de repouso no projetor, conversão de
MOV/AVI/WMV/MKV via ffmpeg, escolha manual de monitor, transições com fade,
vídeo como pad de efeito.

## 1. Dados e importação

- `Track` ganha `Video bool` (`json:"video,omitempty"`). Sem migração; versões
  antigas ignoram o campo. Reordenar, renomear, excluir, avançar
  automaticamente, backup e restauração continuam iguais.
- O botão vira **"＋ Músicas e vídeos"**; arrastar para a sequência aceita vídeo.
- O servidor não muda na importação: MP4/WebM já são guardados como estão.
- Na interface, `probeDuration` passa a usar um `<video>` e devolve também
  `hasVideo = videoWidth > 0`. Com imagem, a faixa recebe `video: true`; MP4 só
  de áudio continua música.
- Arquivo com extensão de vídeo (mp4, m4v, mov, avi, wmv, mkv, mpg, flv, 3gp)
  que terminou **sem imagem** — convertido para WAV, ou MP4 cuja imagem o player
  não decodifica (ex.: HEVC) — gera o aviso: *"«nome» entrou só como áudio.
  Para ver a imagem, exporte em MP4 (H.264)."*
- O servidor passa a entregar `.mp4` como `video/mp4` e `.webm` como
  `video/webm`, e guarda `.m4v` como `.mp4`.
- Vídeo importado como efeito continua só áudio.
- Na lista, faixa de vídeo mostra o ícone ▶︎▭ junto ao número.

## 2. Reprodução na mesa e prévia

- O elemento `music` (hoje `new Audio()`) passa a ser um `<video>` dentro do
  painel do player. Transporte, deixas, volume, EQ (`routeElement`), pânico e
  avanço automático não mudam.
- Faixa de música: o disco atual fica visível. Faixa de vídeo: o disco é
  substituído pelo `<video>` (16:9, fundo preto) — a prévia.
- A prévia segue as mesmas regras do projetor: preta antes do play, após o fim
  e após "Parar"; quadro parado no pause.
- Selo de estado: "VÍDEO EM CENA" para vídeo; indicador "● PROJETOR LIGADO" /
  "○ PROJETOR DESLIGADO".

## 3. Janela do projetor

- Botão **"▭ Projetor"** no menu lateral, abaixo de "Roteiro". Alterna aberto/fechado
  via `POST /api/projector` com `{"open": true|false}`; `GET /api/projector`
  devolve `{"open": bool}`.
- No Windows, o Go:
  1. lista os monitores (`EnumDisplayMonitors` + `GetMonitorInfo`);
  2. escolhe o primeiro **não principal** (função pura `pickProjectorRect`,
     testável: recebe a lista de monitores, devolve retângulo e modo);
  3. cria uma 2ª janela WebView2 **sem bordas, cobrindo o monitor, sempre no
     topo**, carregando `/projetor.html`;
  4. com um monitor só: janela comum 960×540.
- Fechar a mesa fecha o projetor. Fechar o projetor por fora (Alt+F4) **esconde**
  a janela em vez de destruí-la — no `go-webview2` todas as janelas dividem um
  só laço de mensagens e o `WM_DESTROY` de qualquer uma encerra o app. O Go
  então avisa a mesa (`projectorChanged(false)` via `Eval`) e, como garantia, a
  mesa confere `GET /api/projector` a cada 5 s (o Go é a fonte da verdade).
- A janela do projetor não rouba o foco (`WS_EX_NOACTIVATE`; o foco volta para
  a mesa ao abrir): os atalhos Espaço/Esc continuam funcionando na mesa.
- A mesa guarda em `localStorage` se o projetor estava aberto e o reabre ao
  iniciar.
- `projetor.html`: fundo preto, `<video muted>` com `object-fit: contain`,
  cursor oculto, sem controles.
- Linux (`ui_other.go`): o botão abre `/projetor.html` no navegador.
- **Risco a validar primeiro:** `go-webview2` com duas janelas no mesmo
  processo/thread de UI. Plano B: abordagem "popup" (`window.open` +
  `captureStream`, reposicionando a janela pelo Win32).

## 4. Sincronia mesa → projetor

Canal: `BroadcastChannel('deixa-projetor')` (mesma origem). Plano B, se o
canal não atravessar as duas janelas WebView2: eventos do servidor (SSE) em
`GET /api/projector/events`, com a mesa publicando via `POST`.

Mensagens da mesa:

| Mensagem | Efeito no projetor |
|---|---|
| `cena {file, video}` | carrega o arquivo; se `video` for falso, fica preto |
| `play {t}` | vai para `t` e toca |
| `pause {t}` | vai para `t`, pausa, mantém o quadro |
| `seek {t}` | vai para `t` |
| `parar` | pausa e fica preto |
| `tempo {t, tocando}` | pulso a cada 250 ms para correção |

O projetor envia `oi` ao abrir; a mesa responde com `cena` + estado atual
(`play`/`pause` em `t`).

Correção a cada pulso (diferença `d = t_mesa − t_projetor`):

- `|d| > 0,5 s` → `currentTime = t_mesa`;
- `0,04 s < |d| ≤ 0,5 s` → `playbackRate = 1 ± 0,05` até `|d| < 0,01 s`;
- `|d| ≤ 0,04 s` → `playbackRate = 1`.

O projetor é sempre mudo. Sem pulso por 2 s com "tocando", mantém o último
quadro (não pisca preto).

## 5. Erros

| Situação | Comportamento |
|---|---|
| Imagem não decodifica | entra só como áudio + aviso "exporte em MP4 (H.264)" |
| Projetor não abre | toast "Não foi possível abrir o projetor"; mesa segue |
| Monitor desconectado | indicador atualizado; som não é afetado |
| Arquivo de vídeo sumiu | mesmo tratamento do áudio ("Áudio indisponível…") |

## 6. Testes

- **Go:** `pickProjectorRect` (2 monitores, 1 monitor, principal à direita,
  coordenadas negativas); campo `video` no `projeto.json` e ida e volta pelo
  backup; rotas `/api/projector`.
- **Playwright** (versão Linux, mesa e projetor como duas abas), em `e2e/` com
  `package.json` mínimo (`npm test`; `node_modules/` no `.gitignore`):
  - importar MP4 com imagem marca `video: true`; MP4 só áudio não;
  - play/pause/seek/"Parar tudo" refletem no projetor (toca, quadro parado, preto);
  - atraso forçado no projetor é corrigido para menos de 40 ms;
  - projetor aberto no meio da cena entra no ponto certo.
- **Checklist manual no Windows real** (na PR): duas janelas WebView2 no mesmo
  processo; tela cheia no 2º monitor; sincronia medida num vídeo com fala;
  Alt+F4 no projetor; desconectar o monitor durante a reprodução.
