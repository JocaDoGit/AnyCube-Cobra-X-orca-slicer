# Créditos e licenças

## KX-Bridge (a ponte original) — `kx-bridge.exe`

- **Autor:** viewit (KX-Bridge contributors)
- **Projeto:** https://gitea.it-drui.de/viewit/KX-Bridge-Release
- **Licença:** GNU General Public License v3.0

O KX-Bridge é a base de tudo neste repositório. Foi o viewit quem fez a
engenharia reversa do protocolo MQTT da Anycubic Kobra X (para fins de
interoperabilidade) e criou a ponte compatível com Moonraker/Klipper que o
OrcaSlicer usa para enviar e acompanhar impressões. Este projeto **não altera**
a ponte: o `kx-bridge.exe` em `third_party/kx-bridge/` é distribuído sem
modificações. O código-fonte e as atualizações dele ficam no repositório
original acima.

Muito obrigado ao viewit e a todos os colaboradores do KX-Bridge!

## KX-Bridge Tray (este repositório)

Programa para Windows que roda a ponte em segundo plano e adiciona:
assistente de configuração com tutorial, reparo automático da conexão
(credenciais, IP, certificado), instalador, atualização pelo GitHub e
instalação automática do perfil no OrcaSlicer.

- Repositório: https://github.com/JocaDoGit/AnyCube-Cobra-X-orca-slicer

## Avisos

- Projeto **não oficial**, sem vínculo com a Anycubic. "Anycubic", "Kobra" e
  "OrcaSlicer" são marcas dos respectivos donos.
- O certificado de cliente (`anycubic_slicer.crt` / `.key`) **não** é
  distribuído aqui. O KX-Bridge Tray o obtém no próprio computador do usuário,
  a partir do Anycubic Slicer Next instalado.
