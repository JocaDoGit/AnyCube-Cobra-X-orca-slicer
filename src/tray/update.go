//go:build windows

package main

// Atualização pelo GitHub (Releases do repositório).
//
// - Verifica sozinho ~2 vezes por dia (a cada 12 h) se a opção estiver ligada.
// - "Verificar atualizações agora" no menu e no assistente.
// - Para instalar: baixa o KX-Bridge-Setup.exe da release, confere o SHA-256
//   com o checksums.txt da mesma release e roda o instalador em modo --update
//   (ele espera este programa fechar, troca os arquivos e abre a versão nova).
//   Configuração, dados e certificados nunca são apagados.

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Definido no build: -ldflags "-X main.appVersion=3.1.0"
var appVersion = "3.1.0-dev"

const (
	repoOwner   = "JocaDoGit"
	repoName    = "AnyCube-Cobra-X-orca-slicer"
	repoURL     = "https://github.com/" + repoOwner + "/" + repoName
	setupAsset  = "KX-Bridge-Setup.exe"
	sumsAsset   = "checksums.txt"
	checkPeriod = 12 * time.Hour
)

type relAsset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"` // "sha256:…" (GitHub calcula sozinho)
}

type release struct {
	Tag     string     `json:"tag_name"`
	Name    string     `json:"name"`
	Body    string     `json:"body"`
	HTMLURL string     `json:"html_url"`
	Draft   bool       `json:"draft"`
	Pre     bool       `json:"prerelease"`
	Assets  []relAsset `json:"assets"`
}

type updateState struct {
	mu          sync.Mutex
	Current     string `json:"current"`
	Latest      string `json:"latest"`
	Available   bool   `json:"available"`
	Notes       string `json:"notes"`
	PageURL     string `json:"page_url"`
	LastCheck   string `json:"last_check"`
	Error       string `json:"error"`
	Checking    bool   `json:"checking"`
	Installing  bool   `json:"installing"`
	AutoEnabled bool   `json:"auto"`
	rel         *release
}

var upd = &updateState{Current: appVersion}

func (u *updateState) snapshot() map[string]any {
	u.mu.Lock()
	defer u.mu.Unlock()
	return map[string]any{
		"current": u.Current, "latest": u.Latest, "available": u.Available, "notes": u.Notes,
		"page_url": u.PageURL, "last_check": u.LastCheck, "error": u.Error,
		"checking": u.Checking, "installing": u.Installing, "auto": autoUpdateEnabled(), "repo": repoURL,
	}
}

// ---------------------------------------------------------------- versão ----

func parseVer(v string) []int {
	v = strings.TrimPrefix(strings.TrimSpace(strings.ToLower(v)), "v")
	if i := strings.IndexAny(v, "-+ "); i >= 0 {
		v = v[:i]
	}
	var out []int
	for _, p := range strings.Split(v, ".") {
		n, _ := strconv.Atoi(p)
		out = append(out, n)
	}
	for len(out) < 3 {
		out = append(out, 0)
	}
	return out
}

// newer: a > b ?
func newer(a, b string) bool {
	x, y := parseVer(a), parseVer(b)
	for i := 0; i < len(x) && i < len(y); i++ {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return len(x) > len(y)
}

// ---------------------------------------------------------- preferências ----

func autoUpdateEnabled() bool {
	v, ok := regGetString(appKey, "AutoUpdateCheck")
	return !ok || v != "0"
}

func setAutoUpdate(on bool) {
	v := "0"
	if on {
		v = "1"
	}
	regSetString(appKey, "AutoUpdateCheck", v)
}

// ---------------------------------------------------------------- GitHub ----

func httpClient(timeout time.Duration) *http.Client { return &http.Client{Timeout: timeout} }

func fetchLatest() (*release, error) {
	req, _ := http.NewRequest("GET", "https://api.github.com/repos/"+repoOwner+"/"+repoName+"/releases/latest", nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "KX-Bridge-Tray/"+appVersion)
	r, err := httpClient(20 * time.Second).Do(req)
	if err != nil {
		return nil, fmt.Errorf("sem acesso ao GitHub (%v)", err)
	}
	defer r.Body.Close()
	if r.StatusCode == 404 {
		return nil, fmt.Errorf("o repositório ainda não tem nenhuma versão publicada")
	}
	if r.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub respondeu %s", r.Status)
	}
	var rel release
	if err := json.NewDecoder(r.Body).Decode(&rel); err != nil {
		return nil, err
	}
	return &rel, nil
}

// checkForUpdate consulta o GitHub. notify: avisa na bandeja se houver novidade.
func checkForUpdate(notify bool) {
	upd.mu.Lock()
	if upd.Checking {
		upd.mu.Unlock()
		return
	}
	upd.Checking = true
	upd.mu.Unlock()

	rel, err := fetchLatest()
	now := time.Now()
	regSetString(appKey, "LastUpdateCheck", now.Format(time.RFC3339))

	upd.mu.Lock()
	upd.Checking = false
	upd.LastCheck = now.Format("02/01 15:04")
	if err != nil {
		upd.Error = err.Error()
		upd.mu.Unlock()
		return
	}
	upd.Error = ""
	upd.rel = rel
	upd.Latest = strings.TrimPrefix(rel.Tag, "v")
	upd.Notes = rel.Body
	upd.PageURL = rel.HTMLURL
	wasAvail := upd.Available
	upd.Available = newer(rel.Tag, appVersion) && hasAsset(rel, setupAsset)
	avail := upd.Available
	upd.mu.Unlock()

	if avail && notify && !wasAvail {
		balloon("Atualização disponível: v"+strings.TrimPrefix(rel.Tag, "v"),
			"Clique com o botão direito no ícone > Instalar atualização.", false)
	}
}

func hasAsset(rel *release, name string) bool {
	for _, a := range rel.Assets {
		if strings.EqualFold(a.Name, name) {
			return true
		}
	}
	return false
}

func assetURL(rel *release, name string) string {
	for _, a := range rel.Assets {
		if strings.EqualFold(a.Name, name) {
			return a.URL
		}
	}
	return ""
}

// updateLoop: primeira checagem 2 min depois de abrir, depois a cada 12 h.
func updateLoop() {
	time.Sleep(2 * time.Minute)
	for {
		if autoUpdateEnabled() {
			last := time.Time{}
			if v, ok := regGetString(appKey, "LastUpdateCheck"); ok {
				last, _ = time.Parse(time.RFC3339, v)
			}
			upd.mu.Lock()
			never := upd.LastCheck == ""
			upd.mu.Unlock()
			if never || time.Since(last) >= checkPeriod {
				checkForUpdate(true)
			}
		}
		time.Sleep(30 * time.Minute)
	}
}

// ------------------------------------------------------------- instalar ----

func download(url, dst string, max int64) error {
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("User-Agent", "KX-Bridge-Tray/"+appVersion)
	r, err := httpClient(15 * time.Minute).Do(req)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("download falhou: %s", r.Status)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, io.LimitReader(r.Body, max))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func fileSHA256(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// expectedSum lê "hash  nome" do checksums.txt.
func expectedSum(sumsPath, name string) string {
	f, err := os.Open(sumsPath)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 2 && strings.EqualFold(strings.TrimPrefix(fields[1], "*"), name) {
			return strings.ToLower(fields[0])
		}
	}
	return ""
}

// installUpdate baixa, confere e roda o instalador; depois fecha este programa.
func installUpdate() error {
	upd.mu.Lock()
	rel := upd.rel
	if upd.Installing {
		upd.mu.Unlock()
		return fmt.Errorf("a atualização já está em andamento")
	}
	if rel == nil || !upd.Available {
		upd.mu.Unlock()
		return fmt.Errorf("nenhuma atualização disponível")
	}
	upd.Installing = true
	upd.mu.Unlock()
	fail := func(err error) error {
		upd.mu.Lock()
		upd.Installing = false
		upd.Error = err.Error()
		upd.mu.Unlock()
		return err
	}

	tmp := filepath.Join(os.TempDir(), "kxbridge-update-"+strings.TrimPrefix(rel.Tag, "v"))
	os.MkdirAll(tmp, 0755)
	setupPath := filepath.Join(tmp, setupAsset)
	sumsPath := filepath.Join(tmp, sumsAsset)

	// SHA-256 esperado: o "digest" que o GitHub publica para o arquivo ou,
	// se não houver, o checksums.txt da mesma versão.
	want := ""
	for _, a := range rel.Assets {
		if strings.EqualFold(a.Name, setupAsset) && strings.HasPrefix(strings.ToLower(a.Digest), "sha256:") {
			want = strings.ToLower(strings.TrimPrefix(strings.ToLower(a.Digest), "sha256:"))
		}
	}
	balloon("Baixando atualização", "Baixando a versão "+rel.Tag+"…", false)
	if want == "" {
		su := assetURL(rel, sumsAsset)
		if su == "" {
			return fail(fmt.Errorf("não há como conferir o arquivo da versão publicada — atualização cancelada por segurança"))
		}
		if err := download(su, sumsPath, 1<<20); err != nil {
			return fail(err)
		}
		want = expectedSum(sumsPath, setupAsset)
	}
	if err := download(assetURL(rel, setupAsset), setupPath, 300<<20); err != nil {
		return fail(err)
	}
	got, err := fileSHA256(setupPath)
	if err != nil {
		return fail(err)
	}
	if want == "" || want != got {
		os.Remove(setupPath)
		return fail(fmt.Errorf("o arquivo baixado não confere com a assinatura SHA-256 publicada — atualização cancelada"))
	}

	cmd := exec.Command(setupPath, "--update", "--dir", br.dir, "--wait-pid", strconv.Itoa(os.Getpid()))
	cmd.SysProcAttr = &syscall.SysProcAttr{}
	if err := cmd.Start(); err != nil {
		return fail(err)
	}
	// Fecha o tray (e a ponte); o instalador reabre a versão nova.
	pPostMessageW.Call(hwnd, WM_CLOSE, 0, 0)
	return nil
}

func menuCheckUpdate() {
	go func() {
		checkForUpdate(false)
		upd.mu.Lock()
		e, avail, latest := upd.Error, upd.Available, upd.Latest
		upd.mu.Unlock()
		switch {
		case e != "":
			messageBox("Não foi possível verificar atualizações:\n\n"+e, MB_ICONWARNING)
		case avail:
			if messageBox(fmt.Sprintf("Nova versão disponível: v%s (você tem v%s).\n\nInstalar agora? A ponte reinicia em alguns segundos e suas configurações são mantidas.", latest, appVersion), MB_YESNO|MB_ICONINFO) == IDYES {
				menuInstallUpdate()
			}
		default:
			messageBox(fmt.Sprintf("Você já está na versão mais recente (v%s).", appVersion), MB_ICONINFO)
		}
	}()
}

func menuInstallUpdate() {
	go func() {
		if err := installUpdate(); err != nil {
			messageBox("A atualização não foi instalada:\n\n"+err.Error(), MB_ICONWARNING)
		}
	}()
}
