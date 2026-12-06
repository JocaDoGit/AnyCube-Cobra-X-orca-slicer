//go:build windows

package main

// Desinstalação: "KX-Bridge-Tray.exe --uninstall" (usado por Configurações >
// Aplicativos do Windows). Remove atalhos, início automático e registro; os
// arquivos são apagados por um cmd que roda depois que este processo fecha.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"
)

const uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\KXBridgeTray`

const MB_YESNOCANCEL = 0x3
const IDNO = 7

func hiddenCmd(cmdline string) *exec.Cmd {
	c := exec.Command(os.Getenv("ComSpec"))
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: CREATE_NO_WINDOW, CmdLine: `/c ` + cmdline}
	return c
}

func regDeleteKey(path string) {
	advapi32.NewProc("RegDeleteTreeW").Call(HKEY_CURRENT_USER, uintptr(unsafe.Pointer(u16(path))))
}

func runUninstall() {
	dir := filepath.Dir(selfPath())
	r := messageBox("Desinstalar o KX-Bridge Tray?\n\n"+
		"SIM = remover tudo, inclusive configurações e credenciais da impressora\n"+
		"NÃO = remover o programa e manter as pastas config e data\n"+
		"CANCELAR = não desinstalar", MB_YESNOCANCEL|MB_ICONWARNING)
	if r != IDYES && r != IDNO {
		return
	}
	keepConfig := r == IDNO

	// encerra o tray (outras instâncias) e a ponte
	hiddenCmd(fmt.Sprintf(`taskkill /F /FI "PID ne %d" /IM KX-Bridge-Tray.exe`, os.Getpid())).Run()
	hiddenCmd(`taskkill /F /IM kx-bridge.exe`).Run()

	regDelete(runKey, runValueName)
	regDeleteKey(appKey)
	regDeleteKey(uninstallKey)

	for _, p := range []string{
		filepath.Join(os.Getenv("USERPROFILE"), "Desktop", "KX-Bridge.lnk"),
		filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs\KX-Bridge.lnk`),
		filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs\KX-Bridge`),
	} {
		os.RemoveAll(p)
	}
	os.RemoveAll(filepath.Join(os.Getenv("LOCALAPPDATA"), "KXBridgeTray"))

	// Apaga só os arquivos do programa (nunca outros arquivos que estejam na pasta),
	// depois que este processo terminar.
	files := []string{"KX-Bridge-Tray.exe", "kx-bridge.exe", "kx-bridge.log", "kx-bridge.log.1", "LEIA-ME.txt", "NOTICE.md"}
	dirs := []string{}
	if !keepConfig {
		files = append(files, "kx-bridge-args.txt", certFile, keyFile)
		dirs = append(dirs, "config", "data", "tutorial")
	}
	del := ""
	for _, f := range files {
		del += fmt.Sprintf(` & del /f /q "%s"`, filepath.Join(dir, f))
	}
	for _, d := range dirs {
		del += fmt.Sprintf(` & rmdir /s /q "%s"`, filepath.Join(dir, d))
	}
	del += fmt.Sprintf(` & rmdir "%s"`, dir) // só some se ficou vazia

	msg := "KX-Bridge Tray removido."
	if keepConfig {
		msg += "\n\nAs pastas config e data foram mantidas em:\n" + dir
	}
	messageBox(msg, MB_ICONINFO)
	hiddenCmd(`ping -n 3 127.0.0.1 >nul` + del).Start()
}
