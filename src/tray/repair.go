//go:build windows

package main

// Diagnóstico e reparo automático da conexão ponte <-> impressora.
//
// O reparo nunca mexe no OrcaSlicer: o Orca continua em 127.0.0.1:7125.
// Quando o problema é credencial (a impressora gerou usuário/senha novos, por
// exemplo depois de ligar/desligar o modo LAN ou atualizar o firmware), a ponte
// busca as credenciais atuais na própria impressora (/kx/printers/add), e os
// perfis antigos são removidos para que o novo fique como impressora 1, porta 7125.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// --------------------------------------------------------- estado do log ----

type linkState struct {
	State   string `json:"state"`   // connected | credentials | failed | starting | unknown
	Message string `json:"message"` // última linha relevante
	Since   string `json:"since"`
}

func (b *bridge) readLogTail(n int64) string {
	f, err := os.Open(b.logPath())
	if err != nil {
		return ""
	}
	defer f.Close()
	st, _ := f.Stat()
	off := st.Size() - n
	if off < 0 {
		off = 0
	}
	f.Seek(off, io.SeekStart)
	data, _ := io.ReadAll(f)
	return string(data)
}

// linkStatus olha o log da execução atual da ponte.
func (b *bridge) linkStatus() linkState {
	tail := b.readLogTail(256 << 10)
	if i := strings.LastIndex(tail, "KX-Bridge Tray iniciando"); i >= 0 {
		tail = tail[i:]
	}
	lines := strings.Split(strings.ReplaceAll(tail, "\r", ""), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := lines[i]
		switch {
		case strings.Contains(l, "MQTT connected"):
			return linkState{State: "connected", Message: "Impressora conectada", Since: logTime(l)}
		case strings.Contains(l, "Wrong MQTT credentials"):
			return linkState{State: "credentials", Message: "A impressora recusou as credenciais salvas", Since: logTime(l)}
		case strings.Contains(l, "Connection failed") || strings.Contains(l, "Connection attempt failed") || strings.Contains(l, "unreachable"):
			return linkState{State: "failed", Message: strings.TrimSpace(l), Since: logTime(l)}
		}
	}
	if b.running() {
		return linkState{State: "starting", Message: "Ponte iniciando"}
	}
	return linkState{State: "unknown", Message: "Ponte parada"}
}

func logTime(l string) string {
	if len(l) > 10 && l[0] == '[' && l[9] == ']' {
		return l[1:9]
	}
	return ""
}

// ------------------------------------------------------- API da ponte ----

func (b *bridge) api(method, path string, body any) (int, map[string]any, error) {
	var rd io.Reader
	if body != nil {
		j, _ := json.Marshal(body)
		rd = bytes.NewReader(j)
	}
	req, _ := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d%s", b.port, path), rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	c := http.Client{Timeout: 45 * time.Second}
	r, err := c.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer r.Body.Close()
	var m map[string]any
	json.NewDecoder(r.Body).Decode(&m)
	return r.StatusCode, m, nil
}

type bridgePrinter struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	PrinterIP string `json:"printer_ip"`
}

func (b *bridge) listPrinters() ([]bridgePrinter, error) {
	c := http.Client{Timeout: 10 * time.Second}
	r, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/kx/printers", b.port))
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	var res struct {
		Result []bridgePrinter `json:"result"`
	}
	if err := json.NewDecoder(r.Body).Decode(&res); err != nil {
		return nil, err
	}
	return res.Result, nil
}

// waitOnline espera a ponte responder (após um restart).
func (b *bridge) waitOnline(timeout time.Duration) bool {
	end := time.Now().Add(timeout)
	for time.Now().Before(end) {
		if b.online() {
			return true
		}
		time.Sleep(time.Second)
	}
	return false
}

// waitRestart espera a ponte cair (restart pedido pela API) e voltar.
func (b *bridge) waitRestart() bool {
	end := time.Now().Add(12 * time.Second)
	for time.Now().Before(end) && b.online() {
		time.Sleep(500 * time.Millisecond)
	}
	time.Sleep(time.Second)
	return b.waitOnline(60 * time.Second)
}

// waitLink espera o log mostrar conectado/erro depois de (re)iniciar.
func (b *bridge) waitLink(timeout time.Duration) linkState {
	end := time.Now().Add(timeout)
	var st linkState
	for time.Now().Before(end) {
		st = b.linkStatus()
		if st.State == "connected" || st.State == "credentials" {
			return st
		}
		time.Sleep(time.Second)
	}
	return st
}

// backupConfig guarda uma cópia do config.ini antes de mexer (mantém as 5 últimas).
func (b *bridge) backupConfig() {
	src := filepath.Join(b.dir, "config", "config.ini")
	data, err := os.ReadFile(src)
	if err != nil {
		return
	}
	dir := filepath.Join(b.dir, "config", "backups")
	os.MkdirAll(dir, 0755)
	os.WriteFile(filepath.Join(dir, "config-"+time.Now().Format("20060102-150405")+".ini"), data, 0644)
	ents, _ := os.ReadDir(dir)
	var names []string
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), "config-") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for len(names) > 5 {
		os.Remove(filepath.Join(dir, names[0]))
		names = names[1:]
	}
}

// ------------------------------------------------------------- tarefas ----

type job struct {
	mu      sync.Mutex
	Running bool     `json:"running"`
	Kind    string   `json:"kind"`
	Result  string   `json:"result"` // "", ok, error
	Summary string   `json:"summary"`
	Steps   []string `json:"steps"`
	Started time.Time
}

var curJob = &job{}
var lastAutoRepair time.Time

func (j *job) logf(format string, a ...any) {
	j.mu.Lock()
	j.Steps = append(j.Steps, time.Now().Format("15:04:05")+"  "+fmt.Sprintf(format, a...))
	j.mu.Unlock()
}

func (j *job) snapshot() map[string]any {
	j.mu.Lock()
	defer j.mu.Unlock()
	steps := append([]string(nil), j.Steps...)
	return map[string]any{"running": j.Running, "kind": j.Kind, "result": j.Result, "summary": j.Summary, "steps": steps}
}

// startJob roda fn em segundo plano, uma tarefa por vez.
func startJob(kind string, fn func(j *job) (bool, string)) bool {
	curJob.mu.Lock()
	if curJob.Running {
		curJob.mu.Unlock()
		return false
	}
	curJob.Running, curJob.Kind, curJob.Result, curJob.Summary, curJob.Steps, curJob.Started = true, kind, "", "", nil, time.Now()
	curJob.mu.Unlock()
	go func() {
		ok, summary := fn(curJob)
		curJob.mu.Lock()
		curJob.Running = false
		curJob.Summary = summary
		if ok {
			curJob.Result = "ok"
		} else {
			curJob.Result = "error"
		}
		curJob.mu.Unlock()
		title := "Conexão OK"
		if !ok {
			title = "Não foi possível conectar"
		}
		balloon(title, summary, !ok)
		postStatus()
	}()
	return true
}

// ensureBridgeUp garante que o processo da ponte está rodando e respondendo.
func (b *bridge) ensureBridgeUp(j *job) bool {
	if b.online() {
		return true
	}
	b.mu.Lock()
	b.wantRun = true
	b.crashes = 0
	b.mu.Unlock()
	if !b.running() {
		j.logf("Iniciando a ponte…")
		if err := b.start(); err != nil {
			j.logf("Erro ao iniciar: %v", err)
			return false
		}
	} else {
		j.logf("Ponte rodando mas sem responder — aguardando…")
	}
	if b.waitOnline(45 * time.Second) {
		return true
	}
	j.logf("A ponte não respondeu. Reiniciando…")
	b.stop()
	b.mu.Lock()
	b.wantRun = true
	b.mu.Unlock()
	b.start()
	if b.waitOnline(45 * time.Second) {
		return true
	}
	if strings.Contains(b.readLogTail(16<<10), "10048") {
		j.logf("A porta %d está ocupada por outro programa (talvez a ponte antiga no terminal).", b.port)
	}
	return false
}

// regenerate busca credenciais novas na impressora e deixa só esse perfil.
func (b *bridge) regenerate(j *job, ip string) (bool, string) {
	if !b.ensureBridgeUp(j) {
		return false, "A ponte não está iniciando. Veja o log (botão direito no ícone > Abrir log)."
	}
	b.backupConfig()
	j.logf("Buscando credenciais novas na impressora %s…", ip)
	code, res, err := b.api("POST", "/kx/printers/add", map[string]string{"printer_ip": ip, "name": "Anycubic Kobra X"})
	if err != nil || code != 200 {
		msg := ""
		if res != nil {
			msg, _ = res["error"].(string)
		}
		if msg == "" && err != nil {
			msg = err.Error()
		}
		j.logf("A impressora não entregou as credenciais: %s", msg)
		return false, "A impressora não respondeu ao pedido de credenciais. Confira se o Modo LAN está ligado."
	}
	j.logf("Credenciais recebidas. Novo perfil criado na ponte (%v).", res["section"])
	j.logf("Reiniciando a ponte…")
	if !b.waitRestart() {
		return false, "A ponte não voltou depois do reinício. Veja o log."
	}
	// Remove os perfis antigos: o novo é sempre o último da lista.
	for tries := 0; tries < 8; tries++ {
		list, err := b.listPrinters()
		if err != nil {
			j.logf("Não consegui listar os perfis: %v", err)
			break
		}
		if len(list) <= 1 {
			break
		}
		old := list[0]
		j.logf("Removendo perfil antigo %q (%s)…", old.ID, old.PrinterIP)
		if code, _, err := b.api("DELETE", "/kx/printers/"+old.ID, nil); err != nil || code != 200 {
			j.logf("Falha ao remover o perfil %s", old.ID)
			break
		}
		if !b.waitRestart() {
			return false, "A ponte não voltou depois do reinício. Veja o log."
		}
	}
	b.savePrinterIP(ip)
	j.logf("Verificando a conexão com a impressora…")
	st := b.waitLink(40 * time.Second)
	if st.State == "connected" {
		j.logf("Impressora conectada! O OrcaSlicer continua em 127.0.0.1:%d.", b.port)
		return true, fmt.Sprintf("Kobra X (%s) conectada. Orca: 127.0.0.1:%d", ip, b.port)
	}
	j.logf("Ainda sem conexão: %s", st.Message)
	return false, "As credenciais foram refeitas, mas a impressora ainda não conectou. Veja o diagnóstico."
}

// repair: diagnóstico completo + correção automática.
func (b *bridge) repair(j *job, forceIP string) (bool, string) {
	j.logf("Iniciando diagnóstico…")
	// 0) certificado do cliente MQTT (anycubic_slicer.crt/.key)
	if !b.certsOK() {
		ok, msg := b.recoverCerts(j.logf)
		if !ok {
			return false, msg
		}
		if b.running() {
			j.logf("Reiniciando a ponte com o certificado recuperado…")
			b.stop()
		}
	} else {
		j.logf("Certificado da ponte OK.")
	}
	if forceIP != "" {
		if !tcpOpen(forceIP, printerHTTPPort, 3*time.Second) {
			j.logf("Sem resposta da impressora em %s (porta %d).", forceIP, printerHTTPPort)
			return false, "A impressora não respondeu nesse IP. Confira o IP e se o Modo LAN está ligado."
		}
		j.logf("Impressora respondeu em %s.", forceIP)
		return b.regenerate(j, forceIP)
	}

	// 1) ponte
	if !b.ensureBridgeUp(j) {
		return false, "A ponte não está iniciando. Veja o log (botão direito no ícone > Abrir log)."
	}
	j.logf("Ponte OK (porta %d).", b.port)

	// 2) impressora na rede
	ip := b.currentPrinterIP()
	if ip == "" {
		j.logf("Nenhum IP de impressora configurado. Procurando na rede…")
	} else {
		j.logf("Testando a impressora em %s…", ip)
	}
	httpOK := ip != "" && tcpOpen(ip, printerHTTPPort, 3*time.Second)
	mqttOK := ip != "" && tcpOpen(ip, printerMQTTPort, 3*time.Second)
	if !httpOK && !mqttOK {
		if ip != "" {
			j.logf("A impressora não responde em %s. Talvez o IP tenha mudado — procurando na rede…", ip)
		}
		found := scanNetwork()
		switch len(found) {
		case 0:
			j.logf("Nenhuma impressora Anycubic encontrada na rede.")
			return false, "Impressora não encontrada. Ela está ligada, no mesmo Wi-Fi e com o Modo LAN ativado?"
		case 1:
			j.logf("Impressora encontrada em %s.", found[0])
			return b.regenerate(j, found[0])
		default:
			j.logf("Encontrei mais de uma impressora: %s", strings.Join(found, ", "))
			return false, "Há mais de uma impressora na rede. Escolha o IP certo na aba Conectar."
		}
	}
	if !mqttOK {
		j.logf("A impressora responde, mas a porta de controle (%d) está fechada.", printerMQTTPort)
		return false, "A impressora está na rede, mas o Modo LAN parece desligado. Ative em Configurações > Rede > Modo LAN."
	}
	j.logf("Impressora acessível em %s.", ip)

	// 3) estado da conexão MQTT
	st := b.linkStatus()
	if st.State == "starting" || st.State == "unknown" {
		st = b.waitLink(20 * time.Second)
	}
	switch st.State {
	case "connected":
		j.logf("A ponte já está conectada à impressora. Nada a reparar.")
		return true, "Tudo certo: a ponte está conectada à impressora."
	case "credentials":
		j.logf("Problema encontrado: credenciais recusadas pela impressora.")
	default:
		j.logf("Problema encontrado: %s", st.Message)
	}
	return b.regenerate(j, ip)
}

// autoRepairCheck: chamado pelo monitor; repara sozinho erro de credencial.
func autoRepairCheck() {
	if !br.running() || time.Since(lastAutoRepair) < 10*time.Minute {
		return
	}
	st := br.linkStatus()
	if st.State != "credentials" {
		return
	}
	curJob.mu.Lock()
	busy := curJob.Running
	curJob.mu.Unlock()
	if busy {
		return
	}
	lastAutoRepair = time.Now()
	balloon("Reparando conexão", "A impressora recusou as credenciais. Gerando credenciais novas automaticamente…", true)
	startJob("auto", func(j *job) (bool, string) { return br.repair(j, "") })
}

// cleanupMEI apaga pastas temporárias antigas do kx-bridge (PyInstaller),
// que ficam para trás quando a ponte se reinicia pelo painel.
func cleanupMEI() {
	tmp := os.TempDir()
	ents, err := os.ReadDir(tmp)
	if err != nil {
		return
	}
	for _, e := range ents {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "_MEI") {
			continue
		}
		p := filepath.Join(tmp, e.Name())
		info, err := e.Info()
		if err != nil || time.Since(info.ModTime()) < 2*time.Minute {
			continue
		}
		// só pastas do kx-bridge (tem estes arquivos exclusivos dele)
		if _, err := os.Stat(filepath.Join(p, "plugins", "spoolman", "plugin.json")); err != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(p, "static", "orca_filaments.json")); err != nil {
			continue
		}
		os.RemoveAll(p)
	}
}

var _ = net.IPv4len
