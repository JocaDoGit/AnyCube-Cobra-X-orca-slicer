//go:build windows

// KX-Bridge-Setup.exe — instalador do KX-Bridge Tray.
//
// Modo normal: janela para escolher a pasta, extrai os arquivos, cria atalhos,
// início automático e a entrada em "Aplicativos" do Windows.
// Modo --update (usado pelo próprio KX-Bridge Tray): sem janela; espera o tray
// fechar, troca os arquivos e abre a versão nova.
//
// Nunca sobrescreve: config\, data\, kx-bridge-args.txt, anycubic_slicer.crt/.key.
package main

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

//go:embed payload
var payload embed.FS

// Definido no build: -ldflags "-X main.appVersion=3.1.0"
var appVersion = "3.1.0-dev"

const (
	appTitle     = "KX-Bridge Tray"
	trayExe      = "KX-Bridge-Tray.exe"
	repoURL      = "https://github.com/JocaDoGit/AnyCube-Cobra-X-orca-slicer"
	upstreamURL  = "https://gitea.it-drui.de/viewit/KX-Bridge-Release"
	uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\KXBridgeTray`
	runKey       = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValue     = "KX-Bridge Tray"
	appKey       = `Software\KXBridgeTray`
)

// ------------------------------------------------------------------ Win32 ----

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	ole32    = syscall.NewLazyDLL("ole32.dll")

	pRegisterClassExW     = user32.NewProc("RegisterClassExW")
	pCreateWindowExW      = user32.NewProc("CreateWindowExW")
	pDefWindowProcW       = user32.NewProc("DefWindowProcW")
	pGetMessageW          = user32.NewProc("GetMessageW")
	pTranslateMessage     = user32.NewProc("TranslateMessage")
	pDispatchMessageW     = user32.NewProc("DispatchMessageW")
	pIsDialogMessageW     = user32.NewProc("IsDialogMessageW")
	pPostQuitMessage      = user32.NewProc("PostQuitMessage")
	pPostMessageW         = user32.NewProc("PostMessageW")
	pSendMessageW         = user32.NewProc("SendMessageW")
	pSetWindowTextW       = user32.NewProc("SetWindowTextW")
	pGetWindowTextW       = user32.NewProc("GetWindowTextW")
	pShowWindow           = user32.NewProc("ShowWindow")
	pEnableWindow         = user32.NewProc("EnableWindow")
	pDestroyWindow        = user32.NewProc("DestroyWindow")
	pMessageBoxW          = user32.NewProc("MessageBoxW")
	pGetSystemMetrics     = user32.NewProc("GetSystemMetrics")
	pLoadCursorW          = user32.NewProc("LoadCursorW")
	pGetSysColorBrush     = user32.NewProc("GetSysColorBrush")
	pSetFocus             = user32.NewProc("SetFocus")
	pSHBrowseForFolderW   = shell32.NewProc("SHBrowseForFolderW")
	pSHGetPathFromIDListW = shell32.NewProc("SHGetPathFromIDListW")
	pShellExecuteW        = shell32.NewProc("ShellExecuteW")
	pGetModuleHandleW     = kernel32.NewProc("GetModuleHandleW")
	pOpenProcess          = kernel32.NewProc("OpenProcess")
	pWaitForSingleObject  = kernel32.NewProc("WaitForSingleObject")
	pRegCreateKeyExW      = advapi32.NewProc("RegCreateKeyExW")
	pRegSetValueExW       = advapi32.NewProc("RegSetValueExW")
	pRegOpenKeyExW        = advapi32.NewProc("RegOpenKeyExW")
	pRegQueryValueExW     = advapi32.NewProc("RegQueryValueExW")
	pRegDeleteValueW      = advapi32.NewProc("RegDeleteValueW")
	pRegCloseKey          = advapi32.NewProc("RegCloseKey")
	pCreateFontW          = gdi32.NewProc("CreateFontW")
	pCoTaskMemFree        = ole32.NewProc("CoTaskMemFree")
)

const (
	WS_OVERLAPPED        = 0x00000000
	WS_CAPTION           = 0x00C00000
	WS_SYSMENU           = 0x00080000
	WS_MINIMIZEBOX       = 0x00020000
	WS_CHILD             = 0x40000000
	WS_VISIBLE           = 0x10000000
	WS_TABSTOP           = 0x00010000
	WS_EX_CLIENTEDGE     = 0x00000200
	ES_AUTOHSCROLL       = 0x0080
	BS_DEFPUSHBUTTON     = 0x0001
	BS_AUTOCHECKBOX      = 0x0003
	BM_GETCHECK          = 0x00F0
	BM_SETCHECK          = 0x00F1
	WM_DESTROY           = 0x0002
	WM_CLOSE             = 0x0010
	WM_SETFONT           = 0x0030
	WM_COMMAND           = 0x0111
	WM_APP               = 0x8000
	WM_DONE              = WM_APP + 1
	WM_PROGRESS          = WM_APP + 2
	MB_OK                = 0x0
	MB_YESNO             = 0x4
	MB_ICONINFO          = 0x40
	MB_ICONWARNING       = 0x30
	MB_ICONERROR         = 0x10
	IDYES                = 6
	HKEY_CURRENT_USER    = 0x80000001
	KEY_READ             = 0x20019
	KEY_WRITE            = 0x20006
	REG_SZ               = 1
	REG_DWORD            = 4
	SYNCHRONIZE          = 0x00100000
	CREATE_NO_WINDOW     = 0x08000000
	BIF_RETURNONLYFSDIRS = 0x0001
	BIF_NEWDIALOGSTYLE   = 0x0040

	idInstall = 1
	idCancel  = 2
	idBrowse  = 3
)

type point struct{ X, Y int32 }
type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
	_       uint32
}
type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}
type browseInfo struct {
	Owner       uintptr
	Root        uintptr
	DisplayName *uint16
	Title       *uint16
	Flags       uint32
	Fn          uintptr
	LParam      uintptr
	Image       int32
}

func u16(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
func ptr(s string) uintptr { return uintptr(unsafe.Pointer(u16(s))) }

func messageBox(text string, flags uintptr) uintptr {
	r, _, _ := pMessageBoxW.Call(hwnd, ptr(text), ptr("Instalar "+appTitle), flags)
	return r
}

func regSet(path, name string, value any) {
	var h uintptr
	if r, _, _ := pRegCreateKeyExW.Call(HKEY_CURRENT_USER, ptr(path), 0, 0, 0, KEY_WRITE, 0, uintptr(unsafe.Pointer(&h)), 0); r != 0 {
		return
	}
	defer pRegCloseKey.Call(h)
	switch v := value.(type) {
	case string:
		d, _ := syscall.UTF16FromString(v)
		pRegSetValueExW.Call(h, ptr(name), 0, REG_SZ, uintptr(unsafe.Pointer(&d[0])), uintptr(len(d)*2))
	case uint32:
		pRegSetValueExW.Call(h, ptr(name), 0, REG_DWORD, uintptr(unsafe.Pointer(&v)), 4)
	}
}

func regGet(path, name string) string {
	var h uintptr
	if r, _, _ := pRegOpenKeyExW.Call(HKEY_CURRENT_USER, ptr(path), 0, KEY_READ, uintptr(unsafe.Pointer(&h))); r != 0 {
		return ""
	}
	defer pRegCloseKey.Call(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf) * 2)
	if r, _, _ := pRegQueryValueExW.Call(h, ptr(name), 0, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); r != 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

func regDel(path, name string) {
	var h uintptr
	if r, _, _ := pRegOpenKeyExW.Call(HKEY_CURRENT_USER, ptr(path), 0, KEY_WRITE, uintptr(unsafe.Pointer(&h))); r != 0 {
		return
	}
	defer pRegCloseKey.Call(h)
	pRegDeleteValueW.Call(h, ptr(name))
}

func hidden(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: CREATE_NO_WINDOW}
	return c
}

// ---------------------------------------------------------------- instalar ----

type options struct {
	dir                         string
	desktop, startMenu, autorun bool
	launch                      bool
}

// arquivos que pertencem ao usuário: nunca sobrescrever
func keepExisting(name string) bool {
	n := strings.ToLower(name)
	return n == "kx-bridge-args.txt" || n == "anycubic_slicer.crt" || n == "anycubic_slicer.key" ||
		strings.HasPrefix(n, "config/") || strings.HasPrefix(n, "data/")
}

func stopRunning() {
	hidden("taskkill", "/F", "/IM", trayExe).Run()
	hidden("taskkill", "/F", "/IM", "kx-bridge.exe").Run()
	time.Sleep(1500 * time.Millisecond)
}

func payloadSize() int64 {
	var t int64
	fs.WalkDir(payload, "payload", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if i, e := d.Info(); e == nil {
				t += i.Size()
			}
		}
		return nil
	})
	return t
}

// extract copia o payload; progress recebe a mensagem e o percentual (0-100).
func extract(dir string, progress func(string, int)) error {
	total := payloadSize()
	var done int64
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("não consegui criar a pasta: %v", err)
	}
	probe := filepath.Join(dir, ".kx-write-test")
	if err := os.WriteFile(probe, []byte("ok"), 0644); err != nil {
		return fmt.Errorf("sem permissão para gravar em %s.\nEscolha outra pasta (por exemplo dentro de Documentos ou a pasta padrão).", dir)
	}
	os.Remove(probe)
	return fs.WalkDir(payload, "payload", func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == "payload" {
			return err
		}
		rel := strings.TrimPrefix(p, "payload/")
		dst := filepath.Join(dir, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(dst, 0755)
		}
		if keepExisting(rel) {
			if _, err := os.Stat(dst); err == nil {
				return nil
			}
		}
		pct := 0
		if total > 0 {
			pct = int(done * 100 / total)
		}
		progress("Copiando "+rel+"…", pct)
		data, err := payload.ReadFile(p)
		if err != nil {
			return err
		}
		defer func() { done += int64(len(data)); progress("Copiando "+rel+"…", int(done*100/max(total, 1))) }()
		// Troca segura: grava .new e renomeia (o .old é apagado depois).
		tmp := dst + ".new"
		if err := os.WriteFile(tmp, data, 0644); err != nil {
			return fmt.Errorf("falha ao gravar %s: %v", rel, err)
		}
		var lastErr error
		for i := 0; i < 20; i++ { // o exe antigo pode demorar a liberar
			os.Remove(dst + ".old")
			if _, err := os.Stat(dst); err == nil {
				if err := os.Rename(dst, dst+".old"); err != nil {
					lastErr = err
					time.Sleep(500 * time.Millisecond)
					continue
				}
			}
			if err := os.Rename(tmp, dst); err != nil {
				lastErr = err
				time.Sleep(500 * time.Millisecond)
				continue
			}
			os.Remove(dst + ".old")
			lastErr = nil
			break
		}
		if lastErr != nil {
			return fmt.Errorf("não consegui substituir %s (está aberto?): %v", rel, lastErr)
		}
		return nil
	})
}

func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func makeShortcut(lnk, target, workdir string) {
	script := fmt.Sprintf(`$s=(New-Object -ComObject WScript.Shell).CreateShortcut(%s);$s.TargetPath=%s;$s.WorkingDirectory=%s;$s.Description='KX-Bridge - Anycubic Kobra X para OrcaSlicer';$s.Save()`,
		psQuote(lnk), psQuote(target), psQuote(workdir))
	hidden("powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script).Run()
}

func dirSize(dir string) uint32 {
	var total int64
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if i, e := d.Info(); e == nil {
				total += i.Size()
			}
		}
		return nil
	})
	return uint32(total / 1024)
}

func register(o options) {
	exe := filepath.Join(o.dir, trayExe)
	regSet(uninstallKey, "DisplayName", "KX-Bridge Tray (Anycubic Kobra X ↔ OrcaSlicer)")
	regSet(uninstallKey, "DisplayVersion", appVersion)
	regSet(uninstallKey, "Publisher", "JocaDoGit")
	regSet(uninstallKey, "InstallLocation", o.dir)
	regSet(uninstallKey, "DisplayIcon", exe)
	regSet(uninstallKey, "UninstallString", `"`+exe+`" --uninstall`)
	regSet(uninstallKey, "URLInfoAbout", repoURL)
	regSet(uninstallKey, "NoModify", uint32(1))
	regSet(uninstallKey, "NoRepair", uint32(1))
	regSet(uninstallKey, "EstimatedSize", dirSize(o.dir))
	regSet(appKey, "InstallDir", o.dir)
	regSet(appKey, "Initialized", "1")
	if o.autorun {
		regSet(runKey, runValue, `"`+exe+`"`)
	} else {
		regDel(runKey, runValue)
	}
	if o.desktop {
		makeShortcut(filepath.Join(os.Getenv("USERPROFILE"), "Desktop", "KX-Bridge.lnk"), exe, o.dir)
	}
	if o.startMenu {
		makeShortcut(filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs\KX-Bridge.lnk`), exe, o.dir)
	}
}

func launch(dir string) {
	exe := filepath.Join(dir, trayExe)
	pShellExecuteW.Call(0, ptr("open"), ptr(exe), 0, ptr(dir), 1)
}

// --------------------------------------------------------------- --update ----

func runUpdate(args []string) {
	dir, waitPid := "", 0
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--dir":
			if i+1 < len(args) {
				dir = args[i+1]
				i++
			}
		case "--wait-pid":
			if i+1 < len(args) {
				waitPid, _ = strconv.Atoi(args[i+1])
				i++
			}
		}
	}
	if dir == "" {
		dir = regGet(appKey, "InstallDir")
	}
	if dir == "" {
		messageBox("Não sei onde o KX-Bridge está instalado. Rode o instalador normalmente.", MB_ICONERROR)
		return
	}
	if waitPid > 0 {
		if h, _, _ := pOpenProcess.Call(SYNCHRONIZE, 0, uintptr(waitPid)); h != 0 {
			pWaitForSingleObject.Call(h, 20000)
			syscall.CloseHandle(syscall.Handle(h))
		}
	}
	stopRunning()
	if err := extract(dir, func(string, int) {}); err != nil {
		messageBox("A atualização falhou:\n\n"+err.Error(), MB_ICONERROR)
		launch(dir)
		return
	}
	regSet(uninstallKey, "DisplayVersion", appVersion)
	regSet(uninstallKey, "EstimatedSize", dirSize(dir))
	launch(dir)
}

// ------------------------------------------------------------------- janela ----

var (
	hwnd, font                                 uintptr
	editDir, chkDesk, chkStart, chkRun, chkGo  uintptr
	btnInstall, btnBrowse, btnCancel, lblState uintptr
	installing, finished                       bool
	stateText                                  string
	installErr                                 error
	installDir                                 string
)

func ctl(class, text string, style, ex uintptr, x, y, w, h, id int) uintptr {
	hInst, _, _ := pGetModuleHandleW.Call(0)
	c, _, _ := pCreateWindowExW.Call(ex, ptr(class), ptr(text), WS_CHILD|WS_VISIBLE|style,
		uintptr(x), uintptr(y), uintptr(w), uintptr(h), hwnd, uintptr(id), hInst, 0)
	pSendMessageW.Call(c, WM_SETFONT, font, 1)
	return c
}

func getText(h uintptr) string {
	buf := make([]uint16, 1024)
	pGetWindowTextW.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf)
}

func checked(h uintptr) bool { r, _, _ := pSendMessageW.Call(h, BM_GETCHECK, 0, 0); return r == 1 }

func browse() {
	disp := make([]uint16, 260)
	bi := browseInfo{Owner: hwnd, DisplayName: &disp[0], Title: u16("Escolha a pasta de instalação do KX-Bridge"), Flags: BIF_RETURNONLYFSDIRS | BIF_NEWDIALOGSTYLE}
	pidl, _, _ := pSHBrowseForFolderW.Call(uintptr(unsafe.Pointer(&bi)))
	if pidl == 0 {
		return
	}
	defer pCoTaskMemFree.Call(pidl)
	path := make([]uint16, 1024)
	if r, _, _ := pSHGetPathFromIDListW.Call(pidl, uintptr(unsafe.Pointer(&path[0]))); r != 0 {
		p := syscall.UTF16ToString(path)
		// se escolheu uma pasta "genérica", instala numa subpasta KX-Bridge
		if _, err := os.Stat(filepath.Join(p, "kx-bridge.exe")); err != nil && !strings.EqualFold(filepath.Base(p), "KX-Bridge") {
			p = filepath.Join(p, "KX-Bridge")
		}
		pSetWindowTextW.Call(editDir, ptr(p))
	}
}

func startInstall() {
	o := options{
		dir:     strings.TrimSpace(getText(editDir)),
		desktop: checked(chkDesk), startMenu: checked(chkStart), autorun: checked(chkRun), launch: checked(chkGo),
	}
	if o.dir == "" || !filepath.IsAbs(o.dir) {
		messageBox("Escolha uma pasta válida (caminho completo).", MB_ICONWARNING)
		return
	}
	installing = true
	installDir = o.dir
	for _, h := range []uintptr{btnInstall, btnBrowse, editDir, chkDesk, chkStart, chkRun, chkGo} {
		pEnableWindow.Call(h, 0)
	}
	go func() {
		setState := func(s string) { stateText = s; pPostMessageW.Call(hwnd, WM_PROGRESS, 0, 0) }
		setState("Fechando versões abertas…")
		stopRunning()
		err := extract(o.dir, func(s string, _ int) { setState(s) })
		if err == nil {
			setState("Criando atalhos…")
			register(o)
		}
		installErr = err
		pPostMessageW.Call(hwnd, WM_DONE, 0, 0)
		if err == nil && o.launch {
			launch(o.dir)
		}
	}()
}

func wndProc(h, m, w, l uintptr) uintptr {
	switch m {
	case WM_COMMAND:
		switch w & 0xffff {
		case idInstall:
			if finished {
				pDestroyWindow.Call(hwnd)
			} else if !installing {
				startInstall()
			}
		case idBrowse:
			browse()
		case idCancel:
			if !installing || finished {
				pDestroyWindow.Call(hwnd)
			}
		}
		return 0
	case WM_PROGRESS:
		pSetWindowTextW.Call(lblState, ptr(stateText))
		return 0
	case WM_DONE:
		installing = false
		if installErr != nil {
			pSetWindowTextW.Call(lblState, ptr("Erro: "+installErr.Error()))
			messageBox("A instalação falhou:\n\n"+installErr.Error(), MB_ICONERROR)
			for _, c := range []uintptr{btnInstall, btnBrowse, editDir, chkDesk, chkStart, chkRun, chkGo} {
				pEnableWindow.Call(c, 1)
			}
			return 0
		}
		finished = true
		pSetWindowTextW.Call(lblState, ptr("Instalado em "+installDir+". O assistente abre sozinho na primeira vez."))
		pSetWindowTextW.Call(btnInstall, ptr("Concluir"))
		pEnableWindow.Call(btnInstall, 1)
		pShowWindow.Call(btnCancel, 0)
		return 0
	case WM_CLOSE:
		if installing {
			return 0
		}
		pDestroyWindow.Call(h)
		return 0
	case WM_DESTROY:
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(h, m, w, l)
	return r
}

func defaultDir() string {
	if d := regGet(appKey, "InstallDir"); d != "" {
		return d // atualização: mesma pasta
	}
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "KX-Bridge")
}

func main() {
	runtime.LockOSThread()
	args := os.Args[1:]
	for _, a := range args {
		if a == "--update" {
			runUpdate(args)
			return
		}
	}

	if runWebUI() {
		return
	}
	classicUI()
}

// classicUI: janela Win32 simples, usada só se o Edge não estiver disponível.
func classicUI() {
	hInst, _, _ := pGetModuleHandleW.Call(0)
	cur, _, _ := pLoadCursorW.Call(0, 32512)
	bg, _, _ := pGetSysColorBrush.Call(15)
	wc := wndClassEx{WndProc: syscall.NewCallback(wndProc), Instance: hInst, Cursor: cur, Background: bg, ClassName: u16("KXBridgeSetup")}
	wc.Size = uint32(unsafe.Sizeof(wc))
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	font, _, _ = pCreateFontW.Call(^uintptr(14), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, ptr("Segoe UI"))
	bold, _, _ := pCreateFontW.Call(^uintptr(19), 0, 0, 0, 700, 0, 0, 0, 1, 0, 0, 5, 0, ptr("Segoe UI"))

	const W, H = 600, 430
	sx, _, _ := pGetSystemMetrics.Call(0)
	sy, _, _ := pGetSystemMetrics.Call(1)
	hwnd, _, _ = pCreateWindowExW.Call(0, ptr("KXBridgeSetup"), ptr("Instalar "+appTitle+" v"+appVersion),
		WS_OVERLAPPED|WS_CAPTION|WS_SYSMENU|WS_MINIMIZEBOX, (sx-W)/2, (sy-H)/2, W, H, 0, 0, hInst, 0)

	t := ctl("STATIC", "KX-Bridge Tray v"+appVersion, 0, 0, 24, 18, 540, 28, 0)
	pSendMessageW.Call(t, WM_SETFONT, bold, 1)
	ctl("STATIC", "Liga a Anycubic Kobra X ao OrcaSlicer pela rede local, sem terminal aberto.\r\nInclui assistente de configuração, reparo automático e atualizações.", 0, 0, 24, 50, 540, 40, 0)
	ctl("STATIC", "Pasta de instalação:", 0, 0, 24, 102, 300, 20, 0)
	editDir = ctl("EDIT", defaultDir(), WS_TABSTOP|ES_AUTOHSCROLL, WS_EX_CLIENTEDGE, 24, 124, 430, 26, 10)
	btnBrowse = ctl("BUTTON", "Procurar…", WS_TABSTOP, 0, 462, 123, 100, 28, idBrowse)
	ctl("STATIC", "Já tem uma pasta com a ponte (ex.: “cobra x”)? Escolha ela — config, credenciais e IP são mantidos.", 0, 0, 24, 154, 540, 20, 0)
	chkDesk = ctl("BUTTON", "Criar atalho na Área de Trabalho", WS_TABSTOP|BS_AUTOCHECKBOX, 0, 24, 184, 400, 22, 11)
	chkStart = ctl("BUTTON", "Criar atalho no Menu Iniciar", WS_TABSTOP|BS_AUTOCHECKBOX, 0, 24, 208, 400, 22, 12)
	chkRun = ctl("BUTTON", "Iniciar junto com o Windows", WS_TABSTOP|BS_AUTOCHECKBOX, 0, 24, 232, 400, 22, 13)
	chkGo = ctl("BUTTON", "Abrir o KX-Bridge ao terminar", WS_TABSTOP|BS_AUTOCHECKBOX, 0, 24, 256, 400, 22, 14)
	for _, c := range []uintptr{chkDesk, chkStart, chkRun, chkGo} {
		pSendMessageW.Call(c, BM_SETCHECK, 1, 0)
	}
	lblState = ctl("STATIC", "", 0, 0, 24, 288, 540, 36, 0)
	ctl("STATIC", "Créditos: ponte KX-Bridge por viewit (KX-Bridge contributors) — gitea.it-drui.de/viewit/KX-Bridge-Release (GPL v3).\r\nProjeto não oficial, sem vínculo com a Anycubic.", 0, 0, 24, 326, 540, 34, 0)
	btnInstall = ctl("BUTTON", "Instalar", WS_TABSTOP|BS_DEFPUSHBUTTON, 0, 352, 360, 104, 30, idInstall)
	btnCancel = ctl("BUTTON", "Cancelar", WS_TABSTOP, 0, 464, 360, 100, 30, idCancel)

	pShowWindow.Call(hwnd, 1)
	pSetFocus.Call(btnInstall)
	var m msg
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		if r2, _, _ := pIsDialogMessageW.Call(hwnd, uintptr(unsafe.Pointer(&m))); r2 != 0 {
			continue
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}
