//go:build windows

// KX-Bridge Tray — roda o kx-bridge.exe (ponte Moonraker <-> Anycubic Kobra X)
// em segundo plano, sem janela de terminal, com ícone na bandeja do Windows.
//
// Coloque KX-Bridge-Tray.exe na MESMA pasta do kx-bridge.exe.
// Argumentos extras para a ponte (ex.: --printer-ip 192.168.0.50) podem ir em
// kx-bridge-args.txt, na mesma pasta, ou diretamente na linha de comando.
package main

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	appName      = "KX-Bridge Tray"
	runValueName = "KX-Bridge Tray"
	bridgeExe    = "kx-bridge.exe"
	argsFile     = "kx-bridge-args.txt"
	logFile      = "kx-bridge.log"
	maxLogBytes  = 5 << 20
)

// ---------------------------------------------------------------- Win32 ----

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")
	ntdll    = syscall.NewLazyDLL("ntdll.dll")

	pRegisterClassExW        = user32.NewProc("RegisterClassExW")
	pCreateWindowExW         = user32.NewProc("CreateWindowExW")
	pDefWindowProcW          = user32.NewProc("DefWindowProcW")
	pGetMessageW             = user32.NewProc("GetMessageW")
	pTranslateMessage        = user32.NewProc("TranslateMessage")
	pDispatchMessageW        = user32.NewProc("DispatchMessageW")
	pPostMessageW            = user32.NewProc("PostMessageW")
	pPostQuitMessage         = user32.NewProc("PostQuitMessage")
	pCreatePopupMenu         = user32.NewProc("CreatePopupMenu")
	pAppendMenuW             = user32.NewProc("AppendMenuW")
	pTrackPopupMenu          = user32.NewProc("TrackPopupMenu")
	pDestroyMenu             = user32.NewProc("DestroyMenu")
	pSetForegroundWindow     = user32.NewProc("SetForegroundWindow")
	pGetCursorPos            = user32.NewProc("GetCursorPos")
	pLoadIconW               = user32.NewProc("LoadIconW")
	pMessageBoxW             = user32.NewProc("MessageBoxW")
	pRegisterWindowMessageW  = user32.NewProc("RegisterWindowMessageW")
	pDestroyWindow           = user32.NewProc("DestroyWindow")
	pShellNotifyIconW        = shell32.NewProc("Shell_NotifyIconW")
	pShellExecuteW           = shell32.NewProc("ShellExecuteW")
	pExtractIconW            = shell32.NewProc("ExtractIconW")
	pGetModuleHandleW        = kernel32.NewProc("GetModuleHandleW")
	pCreateMutexW            = kernel32.NewProc("CreateMutexW")
	pCreateJobObjectW        = kernel32.NewProc("CreateJobObjectW")
	pSetInformationJobObject = kernel32.NewProc("SetInformationJobObject")
	pAssignProcessToJob      = kernel32.NewProc("AssignProcessToJobObject")
	pTerminateJobObject      = kernel32.NewProc("TerminateJobObject")
	pQueryInformationJob     = kernel32.NewProc("QueryInformationJobObject")
	pOpenProcess             = kernel32.NewProc("OpenProcess")
	pTerminateProcess        = kernel32.NewProc("TerminateProcess")
	pRegOpenKeyExW           = advapi32.NewProc("RegOpenKeyExW")
	pRegCreateKeyExW         = advapi32.NewProc("RegCreateKeyExW")
	pRegSetValueExW          = advapi32.NewProc("RegSetValueExW")
	pRegQueryValueExW        = advapi32.NewProc("RegQueryValueExW")
	pRegDeleteValueW         = advapi32.NewProc("RegDeleteValueW")
	pRegCloseKey             = advapi32.NewProc("RegCloseKey")
	pNtResumeProcess         = ntdll.NewProc("NtResumeProcess")
)

const (
	WM_DESTROY       = 0x0002
	WM_CLOSE         = 0x0010
	WM_COMMAND       = 0x0111
	WM_NULL          = 0x0000
	WM_LBUTTONDBLCLK = 0x0203
	WM_RBUTTONUP     = 0x0205
	WM_APP           = 0x8000
	WM_TRAY          = WM_APP + 1
	WM_STATUS        = WM_APP + 2
	WM_BALLOON       = WM_APP + 3

	NIM_ADD      = 0
	NIM_MODIFY   = 1
	NIM_DELETE   = 2
	NIF_MESSAGE  = 0x1
	NIF_ICON     = 0x2
	NIF_TIP      = 0x4
	NIF_INFO     = 0x10
	NIIF_INFO    = 0x1
	NIIF_WARNING = 0x2

	MF_STRING       = 0x0
	MF_GRAYED       = 0x1
	MF_CHECKED      = 0x8
	MF_SEPARATOR    = 0x800
	TPM_RETURNCMD   = 0x100
	TPM_RIGHTBUTTON = 0x2
	TPM_BOTTOMALIGN = 0x20

	MB_OK          = 0x0
	MB_YESNO       = 0x4
	MB_ICONINFO    = 0x40
	MB_ICONWARNING = 0x30
	MB_ICONERROR   = 0x10
	IDYES          = 6

	HKEY_CURRENT_USER = 0x80000001
	KEY_READ          = 0x20019
	KEY_WRITE         = 0x20006
	REG_SZ            = 1
	REG_DWORD         = 4

	CREATE_SUSPENDED       = 0x00000004
	CREATE_NO_WINDOW       = 0x08000000
	PROCESS_TERMINATE      = 0x0001
	PROCESS_SET_QUOTA      = 0x0100
	PROCESS_SUSPEND_RESUME = 0x0800
	JOB_KILL_ON_CLOSE      = 0x2000
	ERROR_ALREADY_EXISTS   = 183
)

// menu ids
const (
	idOpenPanel = 1 + iota
	idOpenLog
	idOpenFolder
	idEditArgs
	idWizard
	idRepair
	idRestart
	idAutostart
	idExit
	idStatus
	idCheckUpdate
	idInstallUpdate
	idAutoUpdate
	idAbout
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

type notifyIconData struct {
	Size            uint32
	Wnd             uintptr
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            uintptr
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	Version         uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GuidItem        [16]byte
	BalloonIcon     uintptr
}

type jobBasicLimit struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type ioCounters struct{ a, b, c, d, e, f uint64 }

type jobExtendedLimit struct {
	Basic                 jobBasicLimit
	Io                    ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

func u16(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

func copyU16(dst []uint16, s string) {
	src, _ := syscall.UTF16FromString(s)
	if len(src) > len(dst) {
		src = src[:len(dst)]
		src[len(src)-1] = 0
	}
	copy(dst, src)
}

func messageBox(text string, flags uintptr) uintptr {
	r, _, _ := pMessageBoxW.Call(0, uintptr(unsafe.Pointer(u16(text))), uintptr(unsafe.Pointer(u16(appName))), flags)
	return r
}

func shellOpen(target string) {
	pShellExecuteW.Call(0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16(target))), 0, 0, 1)
}

// ------------------------------------------------------------ registry ----

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`
const appKey = `Software\KXBridgeTray`

func regOpen(path string, access uintptr, create bool) (uintptr, bool) {
	var h uintptr
	var r uintptr
	if create {
		r, _, _ = pRegCreateKeyExW.Call(HKEY_CURRENT_USER, uintptr(unsafe.Pointer(u16(path))), 0, 0, 0, access, 0, uintptr(unsafe.Pointer(&h)), 0)
	} else {
		r, _, _ = pRegOpenKeyExW.Call(HKEY_CURRENT_USER, uintptr(unsafe.Pointer(u16(path))), 0, access, uintptr(unsafe.Pointer(&h)))
	}
	return h, r == 0
}

func regGetString(path, name string) (string, bool) {
	h, ok := regOpen(path, KEY_READ, false)
	if !ok {
		return "", false
	}
	defer pRegCloseKey.Call(h)
	buf := make([]uint16, 2048)
	size := uint32(len(buf) * 2)
	var typ uint32
	r, _, _ := pRegQueryValueExW.Call(h, uintptr(unsafe.Pointer(u16(name))), 0, uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r != 0 {
		return "", false
	}
	return syscall.UTF16ToString(buf), true
}

func regSetString(path, name, value string) bool {
	h, ok := regOpen(path, KEY_WRITE, true)
	if !ok {
		return false
	}
	defer pRegCloseKey.Call(h)
	data, _ := syscall.UTF16FromString(value)
	r, _, _ := pRegSetValueExW.Call(h, uintptr(unsafe.Pointer(u16(name))), 0, REG_SZ, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)*2))
	return r == 0
}

func regDelete(path, name string) {
	h, ok := regOpen(path, KEY_WRITE, false)
	if !ok {
		return
	}
	defer pRegCloseKey.Call(h)
	pRegDeleteValueW.Call(h, uintptr(unsafe.Pointer(u16(name))))
}

func selfPath() string {
	p, _ := os.Executable()
	return p
}

func autostartEnabled() bool {
	v, ok := regGetString(runKey, runValueName)
	return ok && strings.Contains(strings.ToLower(v), strings.ToLower(selfPath()))
}

func setAutostart(on bool) {
	if on {
		regSetString(runKey, runValueName, `"`+selfPath()+`"`)
	} else {
		regDelete(runKey, runValueName)
	}
}

// -------------------------------------------------------------- bridge ----

type bridge struct {
	dir      string
	port     int
	mu       sync.Mutex
	cmd      *exec.Cmd
	job      uintptr
	stopping bool
	wantRun  bool
	crashes  int
	exited   chan struct{}
}

func (b *bridge) exePath() string  { return filepath.Join(b.dir, bridgeExe) }
func (b *bridge) logPath() string  { return filepath.Join(b.dir, logFile) }
func (b *bridge) argsPath() string { return filepath.Join(b.dir, argsFile) }

// splitArgs separa uma linha em argumentos, respeitando "aspas".
func splitArgs(s string) []string {
	var out []string
	var cur strings.Builder
	inQ, has := false, false
	for _, r := range s {
		switch {
		case r == '"':
			inQ = !inQ
			has = true
		case (r == ' ' || r == '\t') && !inQ:
			if has {
				out = append(out, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteRune(r)
			has = true
		}
	}
	if has {
		out = append(out, cur.String())
	}
	return out
}

func (b *bridge) loadArgs() []string {
	var args []string
	if data, err := os.ReadFile(b.argsPath()); err == nil {
		for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r", ""), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			args = append(args, splitArgs(line)...)
		}
	}
	for _, a := range os.Args[1:] {
		if !strings.HasPrefix(strings.ToLower(a), "--uninstall") {
			args = append(args, a)
		}
	}
	b.port = 7125
	for i, a := range args {
		if a == "--port" && i+1 < len(args) {
			if p, err := strconv.Atoi(args[i+1]); err == nil {
				b.port = p
			}
		} else if strings.HasPrefix(a, "--port=") {
			if p, err := strconv.Atoi(strings.TrimPrefix(a, "--port=")); err == nil {
				b.port = p
			}
		}
	}
	return args
}

func (b *bridge) hasConfig() bool {
	if _, err := os.Stat(filepath.Join(b.dir, "config", "config.ini")); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(b.dir, ".env")); err == nil {
		return true
	}
	return len(b.loadArgs()) > 0
}

const argsTemplate = `# Argumentos passados ao kx-bridge.exe pelo KX-Bridge Tray.
# Linhas começando com # são ignoradas. Depois de salvar, clique com o botão
# direito no ícone da bandeja > "Reiniciar ponte".
#
# Troque pelo IP da sua Kobra X (veja no painel da impressora: Configurações > Rede):
# --printer-ip 192.168.0.50
#
# Outras opções úteis:
# --port 7125
# --camera-on-print
# --spoolman-server http://192.168.0.10:7912
`

func rotateLog(path string) {
	if st, err := os.Stat(path); err == nil && st.Size() > maxLogBytes {
		os.Remove(path + ".1")
		os.Rename(path, path+".1")
	}
}

// pidsInJob lista os processos dentro do job object.
func pidsInJob(job uintptr) []uint32 {
	buf := make([]uintptr, 2+64) // NumberOfAssigned(uint32)+NumberInList(uint32) cabem no 1º uintptr
	r, _, _ := pQueryInformationJob.Call(job, 3, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)*int(unsafe.Sizeof(buf[0]))), 0)
	if r == 0 {
		return nil
	}
	n := *(*uint32)(unsafe.Pointer(uintptr(unsafe.Pointer(&buf[0])) + 4))
	var out []uint32
	for i := 0; i < int(n) && i+1 < len(buf); i++ {
		out = append(out, uint32(buf[1+i]))
	}
	return out
}

func (b *bridge) start() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cmd != nil {
		return nil
	}
	if _, err := os.Stat(b.exePath()); err != nil {
		return fmt.Errorf("não encontrei %s em %s", bridgeExe, b.dir)
	}
	args := b.loadArgs()
	if !b.online() {
		cleanupMEI() // pastas temporárias velhas da ponte
	}
	rotateLog(b.logPath())
	lf, err := os.OpenFile(b.logPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return err
	}
	fmt.Fprintf(lf, "\n===== %s  %s iniciando: %s %s =====\n", time.Now().Format("2006-01-02 15:04:05"), appName, bridgeExe, strings.Join(args, " "))

	cmd := exec.Command(b.exePath(), args...)
	cmd.Dir = b.dir
	cmd.Stdout = lf
	cmd.Stderr = lf
	cmd.Env = append(os.Environ(), "PYTHONUNBUFFERED=1", "PYTHONUTF8=1", "PYTHONIOENCODING=utf-8")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: CREATE_NO_WINDOW | CREATE_SUSPENDED}
	if err := cmd.Start(); err != nil {
		lf.Close()
		return err
	}

	// Job object: se o Tray fechar/travar, a ponte (e o processo filho do
	// PyInstaller) morre junto — nada fica órfão ocupando a porta 7125.
	job, _, _ := pCreateJobObjectW.Call(0, 0)
	if job != 0 {
		var info jobExtendedLimit
		info.Basic.LimitFlags = JOB_KILL_ON_CLOSE
		pSetInformationJobObject.Call(job, 9, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info))
	}
	h, _, _ := pOpenProcess.Call(PROCESS_SET_QUOTA|PROCESS_TERMINATE|PROCESS_SUSPEND_RESUME, 0, uintptr(cmd.Process.Pid))
	if h != 0 {
		if job != 0 {
			pAssignProcessToJob.Call(job, h)
		}
		pNtResumeProcess.Call(h)
		syscall.CloseHandle(syscall.Handle(h))
	} else {
		// não conseguimos retomar o processo suspenso: aborta
		cmd.Process.Kill()
		cmd.Wait()
		lf.Close()
		if job != 0 {
			syscall.CloseHandle(syscall.Handle(job))
		}
		return fmt.Errorf("falha ao abrir o processo da ponte")
	}

	b.cmd, b.job, b.stopping = cmd, job, false
	b.exited = make(chan struct{})
	started := time.Now()
	go func(cmd *exec.Cmd, lf *os.File, done chan struct{}) {
		err := cmd.Wait()
		fmt.Fprintf(lf, "===== %s  ponte encerrada (%v) =====\n", time.Now().Format("2006-01-02 15:04:05"), err)
		lf.Close()
		b.mu.Lock()
		if b.job != 0 {
			syscall.CloseHandle(syscall.Handle(b.job))
			b.job = 0
		}
		b.cmd = nil
		stopping, want := b.stopping, b.wantRun
		clean := err == nil // saída normal = a ponte pediu para reiniciar (ex.: config salva)
		if clean {
			b.crashes = 0
		} else if time.Since(started) < 30*time.Second {
			b.crashes++
		} else {
			b.crashes = 0
		}
		crashes := b.crashes
		b.mu.Unlock()
		close(done)
		postStatus()
		if stopping || !want {
			return
		}
		if crashes == 3 {
			balloon("A ponte parou várias vezes", "Veja o log (botão direito no ícone > Abrir log). Confira o IP da impressora.", true)
		}
		delay := time.Duration(3<<min(crashes, 4)) * time.Second // 3s .. 48s
		if clean {
			delay = time.Second
		}
		time.Sleep(delay)
		b.mu.Lock()
		want = b.wantRun && b.cmd == nil
		b.mu.Unlock()
		if want {
			b.start()
		}
	}(cmd, lf, b.exited)
	return nil
}

func (b *bridge) stop() {
	b.mu.Lock()
	cmd, job, done := b.cmd, b.job, b.exited
	if cmd == nil {
		b.mu.Unlock()
		return
	}
	b.stopping = true
	b.mu.Unlock()

	// Encerra primeiro o processo Python (filho do bootloader do PyInstaller)
	// para o bootloader apagar a pasta temporária _MEIxxxx; depois força tudo.
	top := uint32(cmd.Process.Pid)
	if job != 0 {
		for _, pid := range pidsInJob(job) {
			if pid == top {
				continue
			}
			if h, _, _ := pOpenProcess.Call(PROCESS_TERMINATE, 0, uintptr(pid)); h != 0 {
				pTerminateProcess.Call(h, 0)
				syscall.CloseHandle(syscall.Handle(h))
			}
		}
	}
	select {
	case <-done:
		return
	case <-time.After(6 * time.Second):
	}
	b.mu.Lock()
	if b.job != 0 {
		pTerminateJobObject.Call(b.job, 1)
	} else if b.cmd != nil {
		b.cmd.Process.Kill()
	}
	b.mu.Unlock()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
}

func (b *bridge) running() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cmd != nil
}

func (b *bridge) online() bool {
	c := http.Client{Timeout: 2 * time.Second}
	r, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/server/info", b.port))
	if err != nil {
		return false
	}
	r.Body.Close()
	return r.StatusCode < 500
}

// ---------------------------------------------------------------- tray ----

var (
	hwnd           uintptr
	nid            notifyIconData
	br             *bridge
	taskbarCreated uintptr
	statusMu       sync.Mutex
	statusText     = "iniciando…"
)

func postStatus() {
	if hwnd != 0 {
		pPostMessageW.Call(hwnd, WM_STATUS, 0, 0)
	}
}

var balloonMu sync.Mutex
var balloonTitle, balloonText string
var balloonWarn bool

func balloon(title, text string, warn bool) {
	balloonMu.Lock()
	balloonTitle, balloonText, balloonWarn = title, text, warn
	balloonMu.Unlock()
	if hwnd != 0 {
		pPostMessageW.Call(hwnd, WM_BALLOON, 0, 0)
	}
}

func addIcon() {
	pShellNotifyIconW.Call(NIM_ADD, uintptr(unsafe.Pointer(&nid)))
}

func refreshTip() {
	statusMu.Lock()
	s := statusText
	statusMu.Unlock()
	copyU16(nid.Tip[:], "KX-Bridge — "+s)
	nid.Flags = NIF_MESSAGE | NIF_ICON | NIF_TIP
	pShellNotifyIconW.Call(NIM_MODIFY, uintptr(unsafe.Pointer(&nid)))
}

func showBalloon() {
	balloonMu.Lock()
	t, x, w := balloonTitle, balloonText, balloonWarn
	balloonMu.Unlock()
	n := nid
	n.Flags = NIF_INFO
	copyU16(n.InfoTitle[:], t)
	copyU16(n.Info[:], x)
	n.InfoFlags = NIIF_INFO
	if w {
		n.InfoFlags = NIIF_WARNING
	}
	pShellNotifyIconW.Call(NIM_MODIFY, uintptr(unsafe.Pointer(&n)))
}

func appendItem(m uintptr, id int, text string, flags uintptr) {
	pAppendMenuW.Call(m, flags, uintptr(id), uintptr(unsafe.Pointer(u16(text))))
}

func showMenu() {
	m, _, _ := pCreatePopupMenu.Call()
	statusMu.Lock()
	s := statusText
	statusMu.Unlock()
	appendItem(m, idStatus, "Status: "+s, MF_STRING|MF_GRAYED)
	pAppendMenuW.Call(m, MF_SEPARATOR, 0, 0)
	appendItem(m, idWizard, "Assistente de configuração…", MF_STRING)
	appendItem(m, idRepair, "Reparar conexão", MF_STRING)
	pAppendMenuW.Call(m, MF_SEPARATOR, 0, 0)
	appendItem(m, idOpenPanel, fmt.Sprintf("Abrir painel da ponte (porta %d)", br.port), MF_STRING)
	appendItem(m, idOpenLog, "Abrir log", MF_STRING)
	appendItem(m, idEditArgs, "Editar argumentos avançados…", MF_STRING)
	appendItem(m, idOpenFolder, "Abrir pasta", MF_STRING)
	pAppendMenuW.Call(m, MF_SEPARATOR, 0, 0)
	appendItem(m, idRestart, "Reiniciar ponte", MF_STRING)
	var chk uintptr
	if autostartEnabled() {
		chk = MF_CHECKED
	}
	appendItem(m, idAutostart, "Iniciar com o Windows", MF_STRING|chk)
	pAppendMenuW.Call(m, MF_SEPARATOR, 0, 0)
	upd.mu.Lock()
	avail, latest := upd.Available, upd.Latest
	upd.mu.Unlock()
	if avail {
		appendItem(m, idInstallUpdate, "⬆ Instalar atualização v"+latest, MF_STRING)
	}
	appendItem(m, idCheckUpdate, "Verificar atualizações agora", MF_STRING)
	var achk uintptr
	if autoUpdateEnabled() {
		achk = MF_CHECKED
	}
	appendItem(m, idAutoUpdate, "Verificar atualizações automaticamente", MF_STRING|achk)
	appendItem(m, idAbout, "Sobre / créditos (v"+appVersion+")", MF_STRING)
	pAppendMenuW.Call(m, MF_SEPARATOR, 0, 0)
	appendItem(m, idExit, "Sair (encerra a ponte)", MF_STRING)

	var pt point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	pSetForegroundWindow.Call(hwnd)
	cmd, _, _ := pTrackPopupMenu.Call(m, TPM_RETURNCMD|TPM_RIGHTBUTTON|TPM_BOTTOMALIGN, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	pPostMessageW.Call(hwnd, WM_NULL, 0, 0)
	pDestroyMenu.Call(m)
	if cmd != 0 {
		onCommand(int(cmd))
	}
}

func ensureArgsFile() {
	if _, err := os.Stat(br.argsPath()); err != nil {
		os.WriteFile(br.argsPath(), []byte(strings.ReplaceAll(argsTemplate, "\n", "\r\n")), 0644)
	}
}

func onCommand(id int) {
	switch id {
	case idOpenPanel:
		shellOpen(fmt.Sprintf("http://127.0.0.1:%d/", br.port))
	case idOpenLog:
		pShellExecuteW.Call(0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16("notepad.exe"))), uintptr(unsafe.Pointer(u16(`"`+br.logPath()+`"`))), 0, 1)
	case idOpenFolder:
		shellOpen(br.dir)
	case idEditArgs:
		ensureArgsFile()
		pShellExecuteW.Call(0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16("notepad.exe"))), uintptr(unsafe.Pointer(u16(`"`+br.argsPath()+`"`))), 0, 1)
	case idWizard:
		openWizard("conectar")
	case idRepair:
		startJob("repair", func(j *job) (bool, string) { return br.repair(j, "") })
		openWizard("diagnostico")
	case idRestart:
		go func() {
			setStatus("reiniciando…")
			br.stop()
			br.mu.Lock()
			br.crashes = 0
			br.mu.Unlock()
			if err := br.start(); err != nil {
				messageBox("Não consegui iniciar a ponte:\n\n"+err.Error(), MB_ICONERROR)
			}
		}()
	case idCheckUpdate:
		menuCheckUpdate()
	case idInstallUpdate:
		menuInstallUpdate()
	case idAutoUpdate:
		setAutoUpdate(!autoUpdateEnabled())
	case idAbout:
		go func() {
			if messageBox(aboutText()+"\n\nAbrir a página do projeto?", MB_YESNO|MB_ICONINFO) == IDYES {
				shellOpen(repoURL)
			}
		}()
	case idAutostart:
		setAutostart(!autostartEnabled())
	case idExit:
		pDestroyWindow.Call(hwnd)
	}
}

func setStatus(s string) {
	statusMu.Lock()
	changed := statusText != s
	statusText = s
	statusMu.Unlock()
	if changed {
		postStatus()
	}
}

func wndProc(h, m, w, l uintptr) uintptr {
	switch {
	case m == WM_TRAY:
		switch l & 0xffff {
		case WM_RBUTTONUP:
			showMenu()
		case WM_LBUTTONDBLCLK:
			openWizard("diagnostico")
		}
		return 0
	case m == WM_STATUS:
		refreshTip()
		return 0
	case m == WM_BALLOON:
		showBalloon()
		return 0
	case m == taskbarCreated && taskbarCreated != 0:
		addIcon() // Explorer reiniciou: recoloca o ícone
		refreshTip()
		return 0
	case m == WM_DESTROY:
		pShellNotifyIconW.Call(NIM_DELETE, uintptr(unsafe.Pointer(&nid)))
		br.mu.Lock()
		br.wantRun = false
		br.mu.Unlock()
		br.stop()
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(h, m, w, l)
	return r
}

func monitor() {
	wasOnline := false
	for {
		on := br.online()
		switch {
		case on:
			ls := br.linkStatus()
			switch ls.State {
			case "connected":
				setStatus(fmt.Sprintf("impressora conectada (Orca: 127.0.0.1:%d)", br.port))
			case "credentials":
				setStatus("credenciais recusadas — reparando")
			case "failed":
				setStatus("sem conexão com a impressora")
			default:
				setStatus(fmt.Sprintf("ponte online (127.0.0.1:%d)", br.port))
			}
			if !wasOnline && ls.State != "credentials" {
				balloon("KX-Bridge online", fmt.Sprintf("Orca pode conectar em 127.0.0.1:%d", br.port), false)
			}
			autoRepairCheck()
		case br.running():
			setStatus("iniciando / sem resposta")
		default:
			br.mu.Lock()
			want := br.wantRun
			br.mu.Unlock()
			if !br.certsOK() {
				setStatus("falta o certificado — abra Reparar conexão")
			} else if want {
				setStatus("parada (tentando de novo)")
			} else {
				setStatus("aguardando configuração — abra o assistente")
			}
		}
		wasOnline = on
		time.Sleep(5 * time.Second)
	}
}

func main() {
	runtime.LockOSThread()

	for _, a := range os.Args[1:] {
		if strings.EqualFold(a, "--uninstall") {
			runUninstall()
			return
		}
	}

	_, _, lastErr := pCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(u16(`Local\KXBridgeTray`))))
	if errno, ok := lastErr.(syscall.Errno); ok && errno == ERROR_ALREADY_EXISTS {
		messageBox("O KX-Bridge Tray já está rodando (veja o ícone perto do relógio).", MB_ICONINFO)
		return
	}

	br = &bridge{dir: filepath.Dir(selfPath()), wantRun: true}
	br.loadArgs()

	if _, err := os.Stat(br.exePath()); err != nil {
		messageBox("Coloque o KX-Bridge-Tray.exe na mesma pasta do kx-bridge.exe.\n\nPasta atual:\n"+br.dir, MB_ICONERROR)
		return
	}

	// Já existe uma ponte rodando (ex.: o terminal antigo)?
	if br.online() {
		if messageBox(fmt.Sprintf("Já existe algo respondendo em 127.0.0.1:%d — provavelmente a ponte aberta no terminal.\n\nFeche o terminal antigo e clique em Sim para continuar (ou Não para sair).", br.port), MB_YESNO|MB_ICONWARNING) != IDYES {
			return
		}
	}

	if err := startWizardServer(); err != nil {
		messageBox("Não consegui abrir o assistente local:\n\n"+err.Error(), MB_ICONWARNING)
	}
	needSetup := br.currentPrinterIP() == ""
	br.wantRun = !needSetup

	firstRun := false
	if _, ok := regGetString(appKey, "Initialized"); !ok {
		firstRun = true
		regSetString(appKey, "Initialized", "1")
		setAutostart(true)
	} else if v, ok := regGetString(runKey, runValueName); ok && !strings.Contains(strings.ToLower(v), strings.ToLower(selfPath())) {
		setAutostart(true) // a pasta mudou: atualiza o caminho do autostart
	}

	hInst, _, _ := pGetModuleHandleW.Call(0)
	className := u16("KXBridgeTrayWnd")
	wc := wndClassEx{WndProc: syscall.NewCallback(wndProc), Instance: hInst, ClassName: className}
	wc.Size = uint32(unsafe.Sizeof(wc))
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	hwnd, _, _ = pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(u16(appName))), 0, 0, 0, 0, 0, 0, 0, hInst, 0)
	taskbarCreated, _, _ = pRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(u16("TaskbarCreated"))))

	icon, _, _ := pExtractIconW.Call(hInst, uintptr(unsafe.Pointer(u16(selfPath()))), 0)
	if icon <= 1 {
		icon, _, _ = pExtractIconW.Call(hInst, uintptr(unsafe.Pointer(u16(br.exePath()))), 0)
	}
	if icon <= 1 {
		icon, _, _ = pLoadIconW.Call(0, 32512) // IDI_APPLICATION
	}
	nid.Size = uint32(unsafe.Sizeof(nid))
	nid.Wnd = hwnd
	nid.ID = 1
	nid.Flags = NIF_MESSAGE | NIF_ICON | NIF_TIP
	nid.CallbackMessage = WM_TRAY
	nid.Icon = icon
	copyU16(nid.Tip[:], "KX-Bridge — iniciando…")
	addIcon()

	certMissing := false
	if !br.certsOK() {
		if ok, _ := br.recoverCerts(func(string, ...any) {}); ok {
			balloon("Certificado recuperado", "O anycubic_slicer.crt/.key foi recriado automaticamente.", false)
		} else {
			certMissing = true
		}
	}
	if certMissing {
		br.wantRun = false
		openWizard("diagnostico")
	} else if !needSetup {
		if err := br.start(); err != nil {
			messageBox("Não consegui iniciar a ponte:\n\n"+err.Error(), MB_ICONERROR)
		}
	}
	if _, done := regGetString(appKey, "WizardDone"); !certMissing && (needSetup || !done) {
		openWizard("tutorial") // primeira vez: tutorial passo a passo
	}
	if firstRun {
		balloon("KX-Bridge rodando em segundo plano", "Botão direito neste ícone para o menu. Ele vai iniciar junto com o Windows.", false)
	}
	go monitor()
	go updateLoop()

	var m msg
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}
