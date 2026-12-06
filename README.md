# KX-Bridge Tray — Anycubic Kobra X ↔ OrcaSlicer

Imprima na **Anycubic Kobra X** direto do **OrcaSlicer**, pela rede local, sem
deixar nenhum terminal aberto.

O KX-Bridge Tray é um programa para Windows que roda a ponte
[**KX-Bridge**](https://gitea.it-drui.de/viewit/KX-Bridge-Release) (criada por
**viewit**) em segundo plano e acrescenta:

- 🧭 **Assistente de configuração** com tutorial ilustrado: Wi‑Fi, Modo LAN e IP da impressora.
- 🔌 **Gerar conexão** com um clique: busca as credenciais na própria impressora.
- 🔧 **Reparo automático**: credenciais recusadas, IP que mudou, ponte travada ou certificado faltando.
- 🧩 **Perfil do OrcaSlicer** instalado automaticamente, já apontando para a ponte.
- ⬆️ **Atualizações pelo GitHub**: verifica 2× por dia e tem o botão “Verificar atualizações agora”.
- 📦 **Instalador** com escolha da pasta, atalhos, início com o Windows e desinstalação.

> Projeto não oficial, sem vínculo com a Anycubic. Veja os [créditos](#créditos).

---

## Sumário

1. [Como funciona](#como-funciona)
2. [Requisitos](#requisitos)
3. [Instalação](#instalação)
4. [Primeiro uso — o assistente](#primeiro-uso--o-assistente)
5. [Configurar o OrcaSlicer](#configurar-o-orcaslicer)
6. [Uso no dia a dia](#uso-no-dia-a-dia)
7. [Reparar conexão](#reparar-conexão)
8. [Atualizações](#atualizações)
9. [Desinstalar](#desinstalar)
10. [Solução de problemas](#solução-de-problemas)
11. [Arquivos e pastas](#arquivos-e-pastas)
12. [Privacidade e segurança](#privacidade-e-segurança)
13. [Para desenvolvedores](#para-desenvolvedores)
14. [Créditos](#créditos)

---

## Como funciona

```
 OrcaSlicer ──(Klipper/Moonraker)──▶ KX-Bridge (127.0.0.1:7125) ──(MQTT/TLS, rede local)──▶ Kobra X
                                          ▲
                                   KX-Bridge Tray
     (roda a ponte escondida, assistente, reparo, atualizações, ícone perto do relógio)
```

- A Kobra X não entende o protocolo que o OrcaSlicer usa para impressoras Klipper.
  A ponte **KX-Bridge** traduz: para o Orca ela parece um Klipper/Moonraker no
  endereço `127.0.0.1:7125`; para a impressora ela fala o protocolo MQTT da Anycubic.
- O **KX-Bridge Tray** cuida da ponte: inicia escondida, reinicia se cair,
  repara a conexão e se atualiza.
- O endereço no Orca **nunca muda** (`127.0.0.1:7125`). Se a impressora trocar de IP
  ou de credenciais, só a ponte é reparada — nada a mexer no fatiador.

## Requisitos

| Item | Detalhe |
|---|---|
| Windows | 10 ou 11, 64 bits |
| Impressora | Anycubic Kobra X no mesmo Wi‑Fi/rede do PC, com **Modo LAN** ligado |
| OrcaSlicer | Versão recente (já tem o perfil oficial da Kobra X) |
| Anycubic Slicer Next | Precisa estar **instalado** (não precisa usar). O programa tira dele o certificado de cliente que a ponte usa. Download: https://anycubic.com/slicerNextDownload |
| Microsoft Edge | Já vem no Windows; o assistente abre numa janela dele |

## Instalação

1. Baixe o **`KX-Bridge-Setup.exe`** da página de
   [Releases](https://github.com/JocaDoGit/AnyCube-Cobra-X-orca-slicer/releases/latest).
2. Abra o instalador. Se o Windows SmartScreen avisar (programa sem assinatura),
   clique em **Mais informações → Executar assim mesmo**.
   É um arquivo só: o programa e a ponte vão dentro dele.
3. O instalador abre numa janela moderna (Boas-vindas → Pasta e opções → Instalação → Pronto).
   Escolha a **pasta de instalação** (padrão: `%LOCALAPPDATA%\Programs\KX-Bridge`)
   e as opções:
   - Criar atalho na Área de Trabalho
   - Criar atalho no Menu Iniciar
   - Iniciar junto com o Windows
   - Abrir o KX-Bridge ao terminar
4. Clique em **Instalar**.

> **Já usava a ponte numa pasta (ex.: `cobra x`)?** Escolha essa mesma pasta no
> instalador. A configuração, as credenciais da impressora e o IP são mantidos —
> o instalador nunca sobrescreve `config\`, `data\`, `kx-bridge-args.txt` nem o certificado.

## Primeiro uso — o assistente

Na primeira vez o assistente abre sozinho (depois: botão direito no ícone →
**Assistente de configuração**). São três abas:

### 1. Preparar a impressora

Na tela da Kobra X:

1. **Configurações ⚙ › Rede › WLAN** — conecte ao mesmo Wi‑Fi do computador.
2. **Configurações ⚙ › Rede › Modo LAN** — ligue a chave.
   Com o Modo LAN ligado, o app/nuvem da Anycubic deixa de controlar a impressora;
   o controle passa a ser pela rede local (ponte + Orca).
3. Na mesma tela aparece o **IP do Wi‑Fi** da impressora (ex.: `192.168.0.50`). Anote.

> Dica: no roteador, faça uma **reserva de DHCP** para a impressora — assim o IP não muda.
>
> Quer fotos reais no tutorial? Crie uma pasta `tutorial` ao lado do programa com
> `passo1.jpg`, `passo2.jpg` e `passo3.jpg`; elas substituem as ilustrações.

### 2. Conectar

- O assistente mostra o **IP deste computador** e **procura a impressora sozinho** na rede.
- Confira/digite o IP e clique em **Gerar conexão**.
- O programa pede as credenciais à própria impressora, cria o perfil na ponte,
  remove perfis antigos e confirma a conexão. O andamento aparece na tela.

### 3. OrcaSlicer

Veja a próxima seção. No fim, clique em **Concluir**.

## Configurar o OrcaSlicer

1. **Feche o OrcaSlicer** e, na aba 3 do assistente, clique em **Instalar perfil no Orca**.
   O perfil *Anycubic Kobra X 0.4 nozzle - KX-Bridge* é copiado para
   `%APPDATA%\OrcaSlicer\user\…\machine\`.
2. Abra o Orca e, no painel **Impressora**, escolha
   **Anycubic Kobra X 0.4 nozzle - KX-Bridge**.
3. Clique no ícone de **Wi‑Fi** ao lado do nome da impressora e confira:
   - Tipo de host: **Octo/Klipper**
   - Hostname/IP: **127.0.0.1:7125**
   - **Testar** → conexão bem-sucedida → **OK**
4. Fatie e clique em **Imprimir placa**. A aba **Dispositivo** mostra o painel da
   ponte (temperaturas, câmera, filamentos do ACE).

Alternativa manual: **Arquivo › Importar › Importar configurações** e escolha o
arquivo `src/tray/assets/orca-profile.json` deste repositório.

## Uso no dia a dia

O programa fica no **ícone perto do relógio** (pode estar escondido na setinha `^`).

| Ação | Como |
|---|---|
| Ver status | Passe o mouse no ícone, ou veja a 1ª linha do menu |
| Abrir diagnóstico | Dois cliques no ícone |
| Menu | Botão direito no ícone |

**Itens do menu:**

- **Assistente de configuração…** — abre o assistente (aba Conectar).
- **Reparar conexão** — diagnóstico + correção automática.
- **Abrir painel da ponte** — painel web do KX-Bridge (`http://127.0.0.1:7125`).
- **Abrir log** — `kx-bridge.log`.
- **Editar argumentos avançados…** — `kx-bridge-args.txt` (opções extras da ponte, ex.: `--camera-on-print`).
- **Abrir pasta** — pasta de instalação.
- **Reiniciar ponte**.
- **Iniciar com o Windows** (liga/desliga).
- **Instalar atualização vX** (aparece quando há versão nova).
- **Verificar atualizações agora** / **Verificar atualizações automaticamente**.
- **Sobre / créditos**.
- **Sair** — fecha o programa **e** a ponte.

## Reparar conexão

Botão **Reparar conexão** (menu do ícone, dois cliques no ícone ou aba
*Diagnóstico e reparo*). Ele verifica, nesta ordem:

| Verificação | Se der problema, ele… |
|---|---|
| Certificado `anycubic_slicer.crt/.key` | Procura na **Lixeira** e no **Anycubic Slicer Next** instalado (`cloud_mqtt.dll`), confere o par e grava |
| Ponte rodando e respondendo | Inicia/reinicia; avisa se a porta 7125 estiver ocupada |
| Impressora na rede | Se não responde no IP salvo, **procura na rede**; se achar uma só, passa a usar o IP novo |
| Modo LAN | Se a impressora responde mas a porta de controle (9883) está fechada, avisa para ligar o Modo LAN |
| Credenciais MQTT | Se a impressora recusar, **gera credenciais novas**, cria o perfil novo na ponte e apaga o antigo |
| Conexão final | Espera a ponte confirmar *MQTT connected* |

- **Automático:** quando a impressora recusa as credenciais, o reparo roda
  sozinho em segundo plano (no máximo 1× a cada 10 min) e avisa perto do relógio.
- Antes de mexer, uma cópia do `config.ini` vai para `config\backups\` (guarda as 5 últimas).
- O OrcaSlicer **nunca** precisa ser alterado.

## Atualizações

- O programa consulta as [Releases deste repositório](https://github.com/JocaDoGit/AnyCube-Cobra-X-orca-slicer/releases)
  **2 vezes por dia** (a cada 12 h; a primeira 2 min depois de abrir).
  Dá para desligar em **Verificar atualizações automaticamente**.
- **Verificar atualizações agora**: no menu do ícone ou na aba *Diagnóstico e reparo*.
- Ao instalar, o programa:
  1. baixa o `KX-Bridge-Setup.exe` da versão nova;
  2. **confere o SHA‑256** com a assinatura publicada no GitHub (se não bater, cancela);
  3. fecha, o instalador troca os arquivos na mesma pasta e abre a versão nova.
- Configuração, credenciais, IP e certificado são mantidos.

## Desinstalar

**Configurações do Windows › Aplicativos › KX-Bridge Tray › Desinstalar**
(ou rode `KX-Bridge-Tray.exe --uninstall`). Você escolhe:

- **Sim** — remove tudo, inclusive configuração e credenciais;
- **Não** — remove o programa e mantém `config\` e `data\`.

Só os arquivos do programa são apagados — outros arquivos que você tenha na pasta ficam.

## Solução de problemas

| Sintoma | O que fazer |
|---|---|
| “credenciais recusadas” | **Reparar conexão** (ou espere o reparo automático). Acontece quando o Modo LAN é desligado/ligado, após reset ou atualização de firmware |
| “Impressora não encontrada” | Impressora ligada? Mesmo Wi‑Fi do PC? Modo LAN ligado? Redes de convidados costumam bloquear — use a rede principal |
| “Modo LAN parece desligado” | Na impressora: **Configurações › Rede › Modo LAN** |
| “falta o certificado” | Instale o [Anycubic Slicer Next](https://anycubic.com/slicerNextDownload) e clique **Reparar conexão** |
| “porta 7125 ocupada” | Feche outra cópia da ponte (ex.: um terminal antigo) e clique **Reiniciar ponte** |
| Orca não conecta | Confira host **Octo/Klipper** e **127.0.0.1:7125**; veja se o ícone diz “impressora conectada” |
| Assistente não abre | Ele roda em `http://127.0.0.1:7130` (ou 7131…7139). Abra esse endereço no navegador |
| Pastas `_MEI…` no Temp | São da ponte; o programa apaga as antigas sozinho |

O log fica em `kx-bridge.log` (menu → **Abrir log**). Ao pedir ajuda, anexe o log
(ele não contém a senha da impressora, mas revise antes de publicar).

## Arquivos e pastas

Na pasta de instalação:

| Arquivo/pasta | O que é |
|---|---|
| `KX-Bridge-Tray.exe` | Este programa |
| `kx-bridge.exe` | A ponte KX-Bridge (viewit) |
| `anycubic_slicer.crt` / `.key` | Certificado de cliente MQTT (obtido do Anycubic Slicer Next) |
| `kx-bridge-args.txt` | IP da impressora e argumentos extras da ponte |
| `config\config.ini` | Configuração da ponte, **inclui as credenciais** da impressora |
| `config\backups\` | Cópias automáticas antes de cada reparo |
| `data\` | Arquivos enviados e banco da ponte |
| `kx-bridge.log` | Log (gira em 5 MB → `kx-bridge.log.1`) |
| `tutorial\` | (opcional) suas fotos para o tutorial |

No registro do Windows (usuário atual): `HKCU\Software\KXBridgeTray`,
`…\CurrentVersion\Run\KX-Bridge Tray` e `…\Uninstall\KXBridgeTray`.

## Privacidade e segurança

- Tudo roda **na sua rede local**; nada passa pela nuvem da Anycubic.
- A API do assistente só aceita conexões de `127.0.0.1` e exige um cabeçalho
  próprio, para que sites abertos no navegador não consigam acioná-la.
- Atualizações só são instaladas se o **SHA‑256** bater com o publicado na Release.
- **Não publique** `config\`, `*.key`, `*.crt` nem `kx-bridge-args.txt` — o
  `.gitignore` deste repositório já bloqueia esses arquivos.

## Para desenvolvedores

Veja [`docs/DESENVOLVIMENTO.md`](docs/DESENVOLVIMENTO.md): estrutura do código,
como compilar (`build.sh` / `build.ps1`) e como publicar uma versão (tag `vX.Y.Z`
→ GitHub Actions gera a Release que os programas instalados encontram sozinhos).

## Créditos

- **KX-Bridge** — a ponte original, criada por **viewit (KX-Bridge contributors)**:
  https://gitea.it-drui.de/viewit/KX-Bridge-Release — licença **GPL v3**.
  Foi ele quem fez a engenharia reversa do protocolo da Kobra X e a ponte
  Moonraker usada pelo OrcaSlicer — **a base de todas as melhorias deste projeto**.
  O `kx-bridge.exe` é distribuído sem modificações; obrigado, viewit!
- **KX-Bridge Tray** (assistente, reparo, instalador, atualizações) — JocaDoGit.
- Perfil da Kobra X: baseado no perfil oficial *Anycubic Kobra X 0.4 nozzle* do OrcaSlicer.

Detalhes em [`NOTICE.md`](NOTICE.md). Anycubic, Kobra e OrcaSlicer são marcas
dos respectivos donos; este projeto não é afiliado a eles.
