//go:build windows

package main

// Rede: IPs deste PC, busca da impressora e leitura/gravação do IP.

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	printerHTTPPort = 18910 // HTTP da Kobra X em modo LAN (upload/credenciais)
	printerMQTTPort = 9883  // MQTT/TLS da Kobra X em modo LAN
)

// localIPv4 devolve os IPs IPv4 deste PC (rede privada primeiro).
func localIPv4() []net.IPNet {
	var out []net.IPNet
	ifs, _ := net.Interfaces()
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil || n.IP.IsLinkLocalUnicast() {
				continue
			}
			out = append(out, net.IPNet{IP: n.IP.To4(), Mask: n.Mask})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].IP.IsPrivate() && !out[j].IP.IsPrivate() })
	return out
}

func pcIP() string {
	if ips := localIPv4(); len(ips) > 0 {
		return ips[0].IP.String()
	}
	return ""
}

func tcpOpen(ip string, port int, timeout time.Duration) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort(ip, fmt.Sprint(port)), timeout)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// scanNetwork procura impressoras Anycubic (porta 18910) nas redes /24 deste PC.
func scanNetwork() []string {
	seen := map[string]bool{}
	var targets []string
	for _, n := range localIPv4() {
		if !n.IP.IsPrivate() {
			continue
		}
		base := n.IP.To4()
		prefix := fmt.Sprintf("%d.%d.%d.", base[0], base[1], base[2])
		if seen[prefix] {
			continue
		}
		seen[prefix] = true
		for i := 1; i < 255; i++ {
			if ip := fmt.Sprintf("%s%d", prefix, i); ip != base.String() {
				targets = append(targets, ip)
			}
		}
	}
	var mu sync.Mutex
	var found []string
	var wg sync.WaitGroup
	sem := make(chan struct{}, 128)
	for _, ip := range targets {
		wg.Add(1)
		sem <- struct{}{}
		go func(ip string) {
			defer wg.Done()
			defer func() { <-sem }()
			if tcpOpen(ip, printerHTTPPort, 700*time.Millisecond) {
				mu.Lock()
				found = append(found, ip)
				mu.Unlock()
			}
		}(ip)
	}
	wg.Wait()
	sort.Strings(found)
	return found
}

// argsPrinterIP lê o --printer-ip do kx-bridge-args.txt / linha de comando.
func (b *bridge) argsPrinterIP() string {
	args := b.loadArgs()
	for i, a := range args {
		if a == "--printer-ip" && i+1 < len(args) {
			return args[i+1]
		}
		if strings.HasPrefix(a, "--printer-ip=") {
			return strings.TrimPrefix(a, "--printer-ip=")
		}
	}
	return ""
}

// configPrinterIP lê o IP salvo pela ponte no config.ini ([printer_1] ou [connection]).
func (b *bridge) configPrinterIP() string {
	data, err := os.ReadFile(filepath.Join(b.dir, "config", "config.ini"))
	if err != nil {
		return ""
	}
	sec, first, conn := "", "", ""
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r", ""), "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			sec = strings.ToLower(t[1 : len(t)-1])
			continue
		}
		k, v, ok := strings.Cut(t, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(k), "printer_ip") {
			continue
		}
		v = strings.TrimSpace(v)
		if strings.HasPrefix(sec, "printer_") && first == "" {
			first = v
		} else if sec == "connection" {
			conn = v
		}
	}
	if first != "" {
		return first
	}
	return conn
}

// currentPrinterIP: o que a ponte está realmente usando.
func (b *bridge) currentPrinterIP() string {
	if ip := b.configPrinterIP(); ip != "" {
		return ip
	}
	return b.argsPrinterIP()
}

// savePrinterIP grava --printer-ip no kx-bridge-args.txt, preservando o resto.
func (b *bridge) savePrinterIP(ip string) error {
	ensureArgsFile()
	data, _ := os.ReadFile(b.argsPath())
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r", ""), "\n") {
		t := strings.TrimSpace(line)
		if !strings.HasPrefix(t, "#") && strings.Contains(t, "--printer-ip") {
			parts := splitArgs(t)
			var keep []string
			for i := 0; i < len(parts); i++ {
				if parts[i] == "--printer-ip" {
					i++
					continue
				}
				if strings.HasPrefix(parts[i], "--printer-ip=") {
					continue
				}
				keep = append(keep, parts[i])
			}
			if len(keep) == 0 {
				continue
			}
			line = strings.Join(keep, " ")
		}
		out = append(out, line)
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	out = append(out, "--printer-ip "+ip, "")
	return os.WriteFile(b.argsPath(), []byte(strings.Join(out, "\r\n")), 0644)
}
