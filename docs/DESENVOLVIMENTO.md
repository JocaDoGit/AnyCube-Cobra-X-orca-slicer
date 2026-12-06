# Desenvolvimento

## Estrutura

```
src/tray/            KX-Bridge-Tray.exe (Go, só biblioteca padrão, Win32 via syscall)
  main.go            ícone da bandeja, menu, processo da ponte (job object, log, reinício)
  wizard.go          servidor local do assistente (127.0.0.1:7130+) e API
  repair.go          diagnóstico e reparo (credenciais, IP, ponte)
  certs.go           recuperação do anycubic_slicer.crt/.key (Lixeira / Anycubic Slicer Next)
  netutil.go         IPs do PC, busca da impressora (porta 18910), IP salvo
  update.go          atualização pelas Releases do GitHub (SHA-256)
  uninstall.go       --uninstall
  about.go           créditos
  assets/            wizard.html (assistente) e orca-profile.json (perfil do Orca)
src/setup/           KX-Bridge-Setup.exe (instalador e modo --update)
  ui.go, ui/setup.html  interface moderna do instalador (janela do Edge); main.go tem a janela clássica de reserva
  payload/           arquivos embutidos no instalador (o build copia os .exe aqui)
third_party/kx-bridge/kx-bridge.exe   ponte KX-Bridge (viewit, GPL v3), sem modificações
build.sh / build.ps1                  compilação
.github/workflows/release.yml         publica Release ao enviar uma tag vX.Y.Z
```

## Compilar

Requer [Go](https://go.dev/dl/) 1.21+.

```bash
./build.sh 3.1.0          # Linux/macOS (compila para Windows)
```
```powershell
.\build.ps1 3.1.0         # Windows
```

Saída em `dist/`: **`KX-Bridge-Setup.exe`** (instalador único — o `KX-Bridge-Tray.exe` e a ponte vão dentro dele) e `checksums.txt`. O tray compilado fica em `build/` (intermediário).

## Publicar uma versão (atualiza todos os PCs)

1. Faça o commit das mudanças.
2. Crie e envie a tag:
   ```bash
   git tag v3.1.1
   git push origin v3.1.1
   ```
3. O GitHub Actions compila e cria a Release com `KX-Bridge-Setup.exe` e `checksums.txt`.
4. Os programas instalados encontram a versão nova em até 12 h (ou na hora,
   com **Verificar atualizações agora**).

Regras do atualizador:

- Usa `releases/latest` (Releases marcadas como *pre-release* ou *draft* são ignoradas).
- A versão vem da tag (`v3.1.1` → `3.1.1`) e é comparada número a número.
- A Release **precisa** ter `KX-Bridge-Setup.exe`. O SHA‑256 é conferido com o
  `digest` que o GitHub publica para o arquivo ou, na falta dele, com o
  `checksums.txt`. Se não houver como conferir, ou se não bater, a atualização é cancelada.

Publicando à mão (sem Actions): rode `build`, crie a Release no GitHub com a tag
`vX.Y.Z` e anexe os arquivos de `dist/`.

## Atualizar a ponte KX-Bridge

Troque `third_party/kx-bridge/kx-bridge.exe` pela versão nova do
[repositório original](https://gitea.it-drui.de/viewit/KX-Bridge-Release),
teste e publique uma nova tag. Mantenha os créditos e o aviso de licença GPL v3
(ver `NOTICE.md`).

## API local do assistente

Servidor em `127.0.0.1:7130` (até 7139). Todas as rotas `/api/*` exigem o
cabeçalho `X-KX: 1` e Host `127.0.0.1`.

| Rota | Método | Função |
|---|---|---|
| `/api/status` | GET | estado da ponte, impressora, certificado, Orca, tarefa e atualização |
| `/api/scan` | POST | procura impressoras (porta 18910) nas redes /24 do PC |
| `/api/connect` | POST `{ip}` | gera conexão (credenciais novas) com o IP |
| `/api/repair` | POST | diagnóstico + reparo |
| `/api/orca/install` | POST | copia o perfil para o OrcaSlicer |
| `/api/update/check` · `/install` · `/auto` | POST | atualizações |
| `/api/open?what=panel\|log\|repo\|upstream\|release` | POST | abre páginas/arquivos |

A ponte em si expõe a API dela em `127.0.0.1:7125` (Moonraker + `/kx/*`); o
reparo usa `/kx/printers`, `/kx/printers/add` e `DELETE /kx/printers/{id}`.
