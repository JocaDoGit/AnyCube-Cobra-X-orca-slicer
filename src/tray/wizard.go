//go:build windows

package main

// Assistente de configuração: um servidor HTTP local (só 127.0.0.1) que serve
// a página do assistente e a API usada por ela. A página abre numa janela
// própria do Edge (--app), sem barra de endereço.

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

//go:embed assets/wizard.html
var wizardHTML []byte

//go:embed assets/orca-profile.json
var orcaProfile []byte

const orcaProfileName = "Anycubic Kobra X 0.4 nozzle - KX-Bridge.json"

var wizardPort int

func startWizardServer() error {
	var ln net.Listener
	var err error
	for p := 7130; p < 7140; p++ {
		ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err == nil {
			wizardPort = p
			break
		}
	}
	if ln == nil {
		return err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(wizardHTML)
	})
	// Fotos opcionais do usuário: pasta "tutorial" ao lado do exe (passo1.jpg …).
	mux.HandleFunc("/foto/", func(w http.ResponseWriter, r *http.Request) {
		name := filepath.Base(r.URL.Path)
		for _, ext := range []string{".jpg", ".jpeg", ".png", ".webp"} {
			p := filepath.Join(br.dir, "tutorial", name+ext)
			if _, err := os.Stat(p); err == nil {
				http.ServeFile(w, r, p)
				return
			}
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("/api/status", apiGuard(apiStatus))
	mux.HandleFunc("/api/scan", apiGuard(apiScan))
	mux.HandleFunc("/api/connect", apiGuard(apiConnect))
	mux.HandleFunc("/api/repair", apiGuard(apiRepair))
	mux.HandleFunc("/api/orca/install", apiGuard(apiOrcaInstall))
	mux.HandleFunc("/api/update/check", apiGuard(func(w http.ResponseWriter, r *http.Request) {
		checkForUpdate(false)
		writeJSON(w, upd.snapshot())
	}))
	mux.HandleFunc("/api/update/install", apiGuard(func(w http.ResponseWriter, r *http.Request) {
		err := installUpdate()
		if err != nil {
			writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	}))
	mux.HandleFunc("/api/update/auto", apiGuard(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			On bool `json:"on"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		setAutoUpdate(req.On)
		writeJSON(w, upd.snapshot())
	}))
	mux.HandleFunc("/api/done", apiGuard(func(w http.ResponseWriter, r *http.Request) {
		regSetString(appKey, "WizardDone", "1")
		writeJSON(w, map[string]any{"ok": true})
	}))
	mux.HandleFunc("/api/open", apiGuard(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("what") {
		case "panel":
			shellOpen(fmt.Sprintf("http://127.0.0.1:%d/", br.port))
		case "log":
			onCommand(idOpenLog)
		case "repo":
			shellOpen(repoURL)
		case "upstream":
			shellOpen(upstreamURL)
		case "release":
			upd.mu.Lock()
			u := upd.PageURL
			upd.mu.Unlock()
			if u == "" {
				u = repoURL + "/releases"
			}
			shellOpen(u)
		}
		writeJSON(w, map[string]any{"ok": true})
	}))
	go http.Serve(ln, mux)
	return nil
}

// apiGuard: só aceita chamadas da própria página (protege contra sites que
// tentem acionar a API local pelo navegador).
func apiGuard(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-KX") != "1" || !strings.HasPrefix(r.Host, "127.0.0.1:") {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		h(w, r)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func apiStatus(w http.ResponseWriter, r *http.Request) {
	ip := br.currentPrinterIP()
	st := br.linkStatus()
	online := br.online()
	if !online && br.running() {
		st = linkState{State: "starting", Message: "Ponte iniciando"}
	}
	_, done := regGetString(appKey, "WizardDone")
	writeJSON(w, map[string]any{
		"pc_ip":          pcIP(),
		"printer_ip":     ip,
		"bridge_port":    br.port,
		"bridge_online":  online,
		"bridge_running": br.running(),
		"link":           st,
		"job":            curJob.snapshot(),
		"orca_installed": orcaProfileInstalled(),
		"certs_ok":       br.certsOK(),
		"orca_running":   orcaRunning(),
		"wizard_done":    done,
		"update":         upd.snapshot(),
		"version":        appVersion,
		"upstream":       map[string]string{"name": upstreamName, "author": upstreamAuthor, "url": upstreamURL, "license": upstreamLicense},
	})
}

func apiScan(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"found": scanNetwork(), "pc_ip": pcIP()})
}

func apiConnect(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IP string `json:"ip"`
	}
	json.NewDecoder(r.Body).Decode(&req)
	p := net.ParseIP(strings.TrimSpace(req.IP))
	if p == nil || p.To4() == nil {
		writeJSON(w, map[string]any{"ok": false, "error": "IP inválido. Exemplo: 192.168.0.50"})
		return
	}
	ip := p.To4().String()
	ok := startJob("connect", func(j *job) (bool, string) {
		br.savePrinterIP(ip)
		return br.repair(j, ip)
	})
	writeJSON(w, map[string]any{"ok": ok, "error": map[bool]string{false: "Já existe uma tarefa em andamento."}[ok]})
}

func apiRepair(w http.ResponseWriter, r *http.Request) {
	ok := startJob("repair", func(j *job) (bool, string) { return br.repair(j, "") })
	writeJSON(w, map[string]any{"ok": ok, "error": map[bool]string{false: "Já existe uma tarefa em andamento."}[ok]})
}

// ------------------------------------------------------------ OrcaSlicer ----

func orcaUserDir() string {
	return filepath.Join(os.Getenv("APPDATA"), "OrcaSlicer", "user")
}

func orcaProfileInstalled() bool {
	ents, _ := os.ReadDir(orcaUserDir())
	for _, e := range ents {
		if _, err := os.Stat(filepath.Join(orcaUserDir(), e.Name(), "machine", orcaProfileName)); err == nil {
			return true
		}
	}
	return false
}

func orcaRunning() bool {
	cmd := exec.Command("tasklist", "/FI", "IMAGENAME eq orca-slicer.exe", "/NH")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: CREATE_NO_WINDOW}
	out, err := cmd.Output()
	return err == nil && strings.Contains(strings.ToLower(string(out)), "orca-slicer.exe")
}

func apiOrcaInstall(w http.ResponseWriter, r *http.Request) {
	if orcaRunning() {
		writeJSON(w, map[string]any{"ok": false, "error": "Feche o OrcaSlicer e clique de novo."})
		return
	}
	root := orcaUserDir()
	if _, err := os.Stat(filepath.Dir(root)); err != nil {
		writeJSON(w, map[string]any{"ok": false, "error": "Não encontrei o OrcaSlicer neste computador. Instale e abra o Orca uma vez, depois tente de novo."})
		return
	}
	os.MkdirAll(filepath.Join(root, "default", "machine"), 0755)
	ents, _ := os.ReadDir(root)
	var done []string
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name(), "machine")
		os.MkdirAll(dir, 0755)
		if err := os.WriteFile(filepath.Join(dir, orcaProfileName), orcaProfile, 0644); err == nil {
			done = append(done, e.Name())
		}
	}
	if len(done) == 0 {
		writeJSON(w, map[string]any{"ok": false, "error": "Não consegui gravar o perfil na pasta do Orca."})
		return
	}
	writeJSON(w, map[string]any{"ok": true, "folders": done})
}

// ---------------------------------------------------------- abrir janela ----

func openWizard(tab string) {
	if wizardPort == 0 {
		return
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/?tab=%s&t=%d", wizardPort, tab, time.Now().Unix())
	// Janela própria do Edge (sem barra de endereço). Se não houver Edge, usa o navegador padrão.
	args := fmt.Sprintf(`--app="%s" --window-size=980,760 --user-data-dir="%s"`, url, filepath.Join(os.Getenv("LOCALAPPDATA"), "KXBridgeTray", "wizard"))
	r, _, _ := pShellExecuteW.Call(0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16("msedge.exe"))), uintptr(unsafe.Pointer(u16(args))), 0, 1)
	if r <= 32 {
		shellOpen(url)
	}
}
