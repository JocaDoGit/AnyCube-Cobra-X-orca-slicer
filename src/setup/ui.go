//go:build windows

package main

// Interface moderna do instalador: página HTML (ui/setup.html) servida em
// 127.0.0.1 e aberta numa janela própria do Edge (--app). Se o Edge não abrir,
// main() cai na janela Win32 clássica.

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

//go:embed ui/setup.html
var setupHTML []byte

type installState struct {
	mu       sync.Mutex
	Phase    string `json:"phase"` // idle | installing | done | error
	Percent  int    `json:"percent"`
	Message  string `json:"message"`
	Error    string `json:"error"`
	Dir      string `json:"dir"`
	lastPing time.Time
	pinged   bool
}

var ist = &installState{Phase: "idle", lastPing: time.Now()}

func (s *installState) set(f func(*installState)) {
	s.mu.Lock()
	f(s)
	s.mu.Unlock()
}

func (s *installState) json() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return map[string]any{"phase": s.Phase, "percent": s.Percent, "message": s.Message, "error": s.Error, "dir": s.Dir}
}

func jsonOut(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func guard(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-KX") != "1" || !strings.HasPrefix(r.Host, "127.0.0.1:") {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		ist.set(func(s *installState) { s.lastPing = time.Now(); s.pinged = true })
		h(w, r)
	}
}

// pickFolder abre o seletor de pasta do Windows (na frente da janela do Edge).
func pickFolder(current string) string {
	result := make(chan string)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		ole32.NewProc("CoInitializeEx").Call(0, 2) // COINIT_APARTMENTTHREADED
		// janela dona invisível e "topmost" para o diálogo aparecer na frente
		hInst, _, _ := pGetModuleHandleW.Call(0)
		owner, _, _ := pCreateWindowExW.Call(0x00000008|0x00000080, ptr("STATIC"), ptr(""), 0, 0, 0, 0, 0, 0, 0, hInst, 0)
		disp := make([]uint16, 260)
		bi := browseInfo{Owner: owner, DisplayName: &disp[0], Title: u16("Escolha a pasta de instalação do KX-Bridge"), Flags: BIF_RETURNONLYFSDIRS | BIF_NEWDIALOGSTYLE}
		pidl, _, _ := pSHBrowseForFolderW.Call(uintptr(unsafe.Pointer(&bi)))
		res := ""
		if pidl != 0 {
			path := make([]uint16, 1024)
			if r, _, _ := pSHGetPathFromIDListW.Call(pidl, uintptr(unsafe.Pointer(&path[0]))); r != 0 {
				res = syscall.UTF16ToString(path)
			}
			pCoTaskMemFree.Call(pidl)
		}
		pDestroyWindow.Call(owner)
		result <- res
	}()
	p := <-result
	if p == "" {
		return ""
	}
	if _, err := os.Stat(filepath.Join(p, "kx-bridge.exe")); err != nil && !strings.EqualFold(filepath.Base(p), "KX-Bridge") {
		p = filepath.Join(p, "KX-Bridge")
	}
	return p
}

func existingInfo(dir string) map[string]any {
	_, errTray := os.Stat(filepath.Join(dir, trayExe))
	_, errCfg := os.Stat(filepath.Join(dir, "config", "config.ini"))
	return map[string]any{"installed": errTray == nil, "has_config": errCfg == nil}
}

func runWebUI() bool {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return false
	}
	port := ln.Addr().(*net.TCPAddr).Port
	quit := make(chan struct{})
	var once sync.Once
	stop := func() { once.Do(func() { close(quit) }) }

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(setupHTML)
	})
	mux.HandleFunc("/api/info", guard(func(w http.ResponseWriter, r *http.Request) {
		d := defaultDir()
		info := existingInfo(d)
		info["version"] = appVersion
		info["dir"] = d
		info["repo"] = repoURL
		info["upstream"] = upstreamURL
		jsonOut(w, info)
	}))
	mux.HandleFunc("/api/check", guard(func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, existingInfo(r.URL.Query().Get("dir")))
	}))
	mux.HandleFunc("/api/browse", guard(func(w http.ResponseWriter, r *http.Request) {
		p := pickFolder(r.URL.Query().Get("dir"))
		out := map[string]any{"dir": p}
		if p != "" {
			for k, v := range existingInfo(p) {
				out[k] = v
			}
		}
		jsonOut(w, out)
	}))
	mux.HandleFunc("/api/install", guard(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Dir                               string
			Desktop, StartMenu, Autorun, Open bool
		}
		json.NewDecoder(r.Body).Decode(&req)
		req.Dir = strings.TrimSpace(req.Dir)
		if req.Dir == "" || !filepath.IsAbs(req.Dir) {
			jsonOut(w, map[string]any{"ok": false, "error": "Escolha uma pasta válida (caminho completo)."})
			return
		}
		ist.mu.Lock()
		if ist.Phase == "installing" {
			ist.mu.Unlock()
			jsonOut(w, map[string]any{"ok": false, "error": "A instalação já está em andamento."})
			return
		}
		ist.Phase, ist.Percent, ist.Error, ist.Dir, ist.Message = "installing", 0, "", req.Dir, "Preparando…"
		ist.mu.Unlock()
		o := options{dir: req.Dir, desktop: req.Desktop, startMenu: req.StartMenu, autorun: req.Autorun, launch: req.Open}
		go func() {
			ist.set(func(s *installState) { s.Message = "Fechando versões abertas…"; s.Percent = 2 })
			stopRunning()
			err := extract(o.dir, func(m string, pct int) {
				ist.set(func(s *installState) { s.Message = m; s.Percent = 5 + pct*85/100 })
			})
			if err != nil {
				ist.set(func(s *installState) { s.Phase = "error"; s.Error = err.Error() })
				return
			}
			ist.set(func(s *installState) { s.Message = "Criando atalhos e registrando…"; s.Percent = 93 })
			register(o)
			ist.set(func(s *installState) { s.Phase = "done"; s.Percent = 100; s.Message = "Instalação concluída" })
		}()
		jsonOut(w, map[string]any{"ok": true})
	}))
	mux.HandleFunc("/api/status", guard(func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, ist.json())
	}))
	mux.HandleFunc("/api/finish", guard(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Open bool }
		json.NewDecoder(r.Body).Decode(&req)
		ist.mu.Lock()
		dir, ok := ist.Dir, ist.Phase == "done"
		ist.mu.Unlock()
		if ok && req.Open {
			launch(dir)
		}
		jsonOut(w, map[string]any{"ok": true})
		go func() { time.Sleep(400 * time.Millisecond); stop() }()
	}))
	mux.HandleFunc("/api/open", guard(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("what") {
		case "repo":
			pShellExecuteW.Call(0, ptr("open"), ptr(repoURL), 0, 0, 1)
		case "upstream":
			pShellExecuteW.Call(0, ptr("open"), ptr(upstreamURL), 0, 0, 1)
		}
		jsonOut(w, map[string]any{"ok": true})
	}))
	go http.Serve(ln, mux)

	url := fmt.Sprintf("http://127.0.0.1:%d/", port)
	profile := filepath.Join(os.Getenv("LOCALAPPDATA"), "KXBridgeTray", "setup-ui")
	args := fmt.Sprintf(`--app="%s" --window-size=860,640 --user-data-dir="%s" --no-first-run`, url, profile)
	if r, _, _ := pShellExecuteW.Call(0, ptr("open"), ptr("msedge.exe"), ptr(args), 0, 1); r <= 32 {
		ln.Close()
		return false
	}

	// Encerra quando a página pedir, ou se a janela for fechada (sem "ping")
	// enquanto não houver instalação em andamento.
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	start := time.Now()
	for {
		select {
		case <-quit:
			return true
		case <-tick.C:
			ist.mu.Lock()
			idle := time.Since(ist.lastPing)
			busy := ist.Phase == "installing"
			pinged := ist.pinged
			ist.mu.Unlock()
			if busy {
				continue
			}
			if !pinged && time.Since(start) > 25*time.Second {
				ln.Close() // a página nunca abriu -> janela clássica
				return false
			}
			if pinged && idle > 12*time.Second {
				return true // janela fechada pelo usuário
			}
		}
	}
}
