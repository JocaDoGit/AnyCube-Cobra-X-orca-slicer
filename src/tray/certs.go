//go:build windows

package main

// Recuperação automática do certificado do cliente MQTT (anycubic_slicer.crt/.key).
//
// A ponte precisa desses dois arquivos ao lado do kx-bridge.exe. Eles são o
// certificado de cliente que o Anycubic Slicer Next usa e ficam embutidos no
// cloud_mqtt.dll dele. Se faltarem, procuramos:
//   1. na Lixeira (arquivo apagado por engano);
//   2. numa instalação do Anycubic Slicer Next (cloud_mqtt.dll).
// Cada chave encontrada só é usada se formar um par válido com o certificado.

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	certFile = "anycubic_slicer.crt"
	keyFile  = "anycubic_slicer.key"
)

func (b *bridge) certPath() string { return filepath.Join(b.dir, certFile) }
func (b *bridge) keyPath() string  { return filepath.Join(b.dir, keyFile) }

// certsOK: os dois arquivos existem e formam um par válido.
func (b *bridge) certsOK() bool {
	c, err1 := os.ReadFile(b.certPath())
	k, err2 := os.ReadFile(b.keyPath())
	if err1 != nil || err2 != nil {
		return false
	}
	_, err := tls.X509KeyPair(c, k)
	return err == nil
}

// pemBlocks extrai todos os blocos PEM (texto) de um arquivo binário/texto.
func pemBlocks(data []byte) (certs, keys [][]byte) {
	rest := data
	for {
		i := bytes.Index(rest, []byte("-----BEGIN "))
		if i < 0 {
			return
		}
		rest = rest[i:]
		j := bytes.Index(rest, []byte("-----END "))
		if j < 0 {
			return
		}
		k := bytes.Index(rest[j+9:], []byte("-----"))
		if k < 0 {
			return
		}
		end := j + 9 + k + 5
		raw := append([]byte(nil), rest[:end]...)
		rest = rest[end:]
		blk, _ := pem.Decode(raw)
		if blk == nil {
			continue
		}
		norm := pem.EncodeToMemory(blk)
		switch {
		case blk.Type == "CERTIFICATE":
			certs = append(certs, norm)
		case strings.HasSuffix(blk.Type, "PRIVATE KEY") && !strings.Contains(blk.Type, "ENCRYPTED"):
			keys = append(keys, norm)
		}
	}
}

func isSlicerCert(c []byte) bool {
	blk, _ := pem.Decode(c)
	if blk == nil {
		return false
	}
	crt, err := x509.ParseCertificate(blk.Bytes)
	return err == nil && strings.EqualFold(crt.Subject.CommonName, "AnycubicSlicer")
}

// candidatos: arquivos onde o par pode estar.
func certCandidates(log func(string, ...any)) []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		if !seen[strings.ToLower(p)] {
			seen[strings.ToLower(p)] = true
			out = append(out, p)
		}
	}
	// 1) Lixeira (C: e o drive do programa)
	drives := []string{`C:\`}
	if v := filepath.VolumeName(br.dir); v != "" && !strings.EqualFold(v+`\`, `C:\`) {
		drives = append(drives, v+`\`)
	}
	for _, d := range drives {
		root := filepath.Join(d, "$Recycle.Bin")
		filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				if e != nil && e.IsDir() && p != root {
					return fs.SkipDir
				}
				return nil
			}
			if e.IsDir() {
				return nil
			}
			name := strings.ToLower(e.Name())
			if name == keyFile || name == certFile || strings.HasSuffix(name, ".key") || strings.HasSuffix(name, ".crt") || name == "cloud_mqtt.dll" {
				add(p)
			}
			return nil
		})
	}
	// 2) Anycubic Slicer Next instalado
	roots := []string{
		os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramW6432"),
		os.Getenv("LOCALAPPDATA"), os.Getenv("APPDATA"),
	}
	for _, r := range roots {
		if r == "" {
			continue
		}
		ents, err := os.ReadDir(r)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if !e.IsDir() || !strings.Contains(strings.ToLower(e.Name()), "anycubic") {
				continue
			}
			base := filepath.Join(r, e.Name())
			filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if !d.IsDir() && strings.EqualFold(d.Name(), "cloud_mqtt.dll") {
					add(p)
				}
				return nil
			})
		}
	}
	return out
}

// recoverCerts tenta recriar anycubic_slicer.crt/.key. Retorna (ok, mensagem).
func (b *bridge) recoverCerts(log func(string, ...any)) (bool, string) {
	if b.certsOK() {
		return true, "Certificado OK."
	}
	log("Certificado da ponte ausente ou inválido. Procurando…")
	var certs, keys [][]byte
	if c, err := os.ReadFile(b.certPath()); err == nil {
		cs, _ := pemBlocks(c)
		certs = append(certs, cs...)
	}
	for _, p := range certCandidates(log) {
		st, err := os.Stat(p)
		if err != nil || st.Size() > 200<<20 {
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		cs, ks := pemBlocks(data)
		if len(cs)+len(ks) == 0 {
			continue
		}
		where := "Lixeira"
		if strings.EqualFold(filepath.Base(p), "cloud_mqtt.dll") && !strings.Contains(strings.ToLower(p), "$recycle.bin") {
			where = "Anycubic Slicer Next"
		}
		log("Encontrei %d certificado(s) e %d chave(s) em: %s", len(cs), len(ks), where)
		certs = append(certs, cs...)
		keys = append(keys, ks...)
	}
	// Prioriza o certificado "AnycubicSlicer".
	var ordered [][]byte
	for _, c := range certs {
		if isSlicerCert(c) {
			ordered = append(ordered, c)
		}
	}
	for _, c := range certs {
		if !isSlicerCert(c) {
			ordered = append(ordered, c)
		}
	}
	for _, c := range ordered {
		for _, k := range keys {
			if _, err := tls.X509KeyPair(c, k); err == nil {
				if err := os.WriteFile(b.certPath(), c, 0644); err != nil {
					return false, fmt.Sprintf("Não consegui gravar %s: %v", certFile, err)
				}
				if err := os.WriteFile(b.keyPath(), k, 0600); err != nil {
					return false, fmt.Sprintf("Não consegui gravar %s: %v", keyFile, err)
				}
				log("Certificado e chave recuperados e conferidos.")
				return true, "Certificado da ponte recuperado."
			}
		}
	}
	log("Não encontrei uma chave válida.")
	return false, "Falta a chave anycubic_slicer.key. Instale o Anycubic Slicer Next (o programa tira a chave dele) e clique em Reparar de novo."
}
