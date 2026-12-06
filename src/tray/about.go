//go:build windows

package main

// Créditos exibidos em "Sobre", no assistente e no instalador.

const (
	upstreamName    = "KX-Bridge"
	upstreamAuthor  = "viewit (KX-Bridge contributors)"
	upstreamURL     = "https://gitea.it-drui.de/viewit/KX-Bridge-Release"
	upstreamLicense = "GNU GPL v3.0"
)

func aboutText() string {
	return "KX-Bridge Tray v" + appVersion + "\n" +
		"Assistente, reparo automático e instalador para Anycubic Kobra X + OrcaSlicer.\n" +
		repoURL + "\n\n" +
		"CRÉDITOS\n" +
		"A ponte (kx-bridge.exe) é o projeto " + upstreamName + ", criado por " + upstreamAuthor + ".\n" +
		"Foi ele quem fez a engenharia reversa do protocolo da Kobra X e a ponte Moonraker que o OrcaSlicer usa — base de todas as melhorias deste projeto.\n" +
		upstreamURL + "  (licença " + upstreamLicense + ")\n\n" +
		"Projeto não oficial, sem vínculo com a Anycubic."
}
