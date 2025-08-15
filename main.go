package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
)

type Options struct {
	domain        string
	port          int
	nginxDir      string
	serverIP      string
	dryRun        bool
	skipCertbot   bool
	forceRewrite  bool
}

func main() {
	var opt Options

	flag.StringVar(&opt.domain, "domain", "", "Domena lub subdomena (np. example.com lub api.example.com) [wymagane]")
	flag.IntVar(&opt.port, "port", 3000, "Lokalny port aplikacji (np. 3000)")
	flag.StringVar(&opt.nginxDir, "nginx-dir", "/etc/nginx", "Katalog Nginx (zawierający sites-available i sites-enabled)")
	flag.BoolVar(&opt.dryRun, "dry-run", false, "Pokaż co by zostało zrobione (bez zmian w systemie)")
	flag.BoolVar(&opt.skipCertbot, "skip-certbot", false, "Pomiń uruchamianie certbota")
	flag.BoolVar(&opt.forceRewrite, "force", false, "Nadpisz istniejącą konfigurację bez pytania")
	flag.Parse()

	if err := run(opt); err != nil {
		fmt.Fprintf(os.Stderr, "BŁĄD: %v\n", err)
		os.Exit(1)
	}
}

func run(opt Options) error {
	if opt.domain == "" {
		return errors.New("podaj -domain")
	}
	if opt.port <= 0 || opt.port > 65535 {
		return fmt.Errorf("nieprawidłowy port: %d", opt.port)
	}
	// Wymagane uprawnienia roota (tworzenie w /etc/nginx, reload usługi)
	if geteuid() != 0 && !opt.dryRun {
		return errors.New("uruchom jako root (sudo), albo użyj -dry-run do podglądu")
	}

	isApex, apex, err := isApexDomain(opt.domain)
	if err != nil {
		return fmt.Errorf("nie udało się określić apex dla domeny %q: %w", opt.domain, err)
	}

	serverNames := []string{opt.domain}
	if isApex {
		// Dodaj www dla domeny głównej
		www := "www." + apex
		if www != opt.domain {
			serverNames = []string{apex, www}
		}
	}

	confName := confFileName(serverNames[0])
	sitesAvailable := filepath.Join(opt.nginxDir, "sites-available")
	sitesEnabled := filepath.Join(opt.nginxDir, "sites-enabled")
	confPath := filepath.Join(sitesAvailable, confName)
	linkPath := filepath.Join(sitesEnabled, confName)

	confBody := nginxConf(serverNames, opt.port)

	// Wyświetl plan (dry-run)
	if opt.dryRun {
		fmt.Println("=== DRY RUN ===")
		fmt.Printf("Plik konfiguracyjny: %s\n", confPath)
		fmt.Printf("Symlink:            %s -> %s\n", linkPath, confPath)
		fmt.Printf("\n--- Zawartość %s ---\n%s\n", confPath, confBody)
		fmt.Printf("\nPolecenia:\n  nginx -t\n  systemctl reload nginx (fallback: nginx -s reload)\n")
		if !opt.skipCertbot {
			fmt.Printf("  certbot --nginx %s\n", strings.Join(certbotArgs(serverNames), " "))
		}
		return nil
	}

	// Utwórz katalogi jeśli trzeba
	if err := os.MkdirAll(sitesAvailable, 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", sitesAvailable, err)
	}
	if err := os.MkdirAll(sitesEnabled, 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", sitesEnabled, err)
	}

	// Backup jeśli istnieje i nie wymuszone
	if exists(confPath) && !opt.forceRewrite {
		bak := confPath + "." + time.Now().Format("20060102-150405") + ".bak"
		if err := copyFile(confPath, bak); err != nil {
			return fmt.Errorf("backup %s -> %s: %w", confPath, bak, err)
		}
	}

	// Zapisz konfigurację
	if err := os.WriteFile(confPath, []byte(confBody), 0o644); err != nil {
		return fmt.Errorf("zapis %s: %w", confPath, err)
	}

	// Symlink do sites-enabled
	if exists(linkPath) {
		// sprawdź czy wskazuje na confPath
		if target, _ := os.Readlink(linkPath); target != confPath {
			_ = os.Remove(linkPath)
		}
	}
	if !exists(linkPath) {
		if err := os.Symlink(confPath, linkPath); err != nil {
			return fmt.Errorf("symlink %s -> %s: %w", linkPath, confPath, err)
		}
	}

	// nginx -t
	if out, err := runCmd("nginx", "-t"); err != nil {
		return fmt.Errorf("nginx -t nie powiodło się:\n%s", out)
	}

	// reload nginx
	if out, err := runCmd("systemctl", "reload", "nginx"); err != nil {
		// fallback
		if out2, err2 := runCmd("nginx", "-s", "reload"); err2 != nil {
			return fmt.Errorf("reload nginx nie powiódł się (systemctl i fallback):\n1) %s\n2) %s", out, out2)
		}
	}

	// certbot
	if !opt.skipCertbot {
		args := append([]string{"--nginx", "--non-interactive", "--agree-tos", "-m", "admin@" + apex, "--redirect"}, certbotArgs(serverNames)...)
		if out, err := runCmd("certbot", args...); err != nil {
			return fmt.Errorf("certbot nie powiódł się:\n%s", out)
		}
	}

	fmt.Println("✅ Gotowe.")
	return nil
}

func nginxConf(serverNames []string, port int) string {
	serverNameLine := strings.Join(serverNames, " ")
	// Minimalna, bez SSL — reverse proxy na lokalny port
	return fmt.Sprintf(`
server {
    listen 80;
    listen [::]:80;
    server_name %s;

    # (opcjonalnie) zwiększ limit uploadu
    client_max_body_size 64m;

    # Dodatkowa ochrona na HTTP (przeniesie do HTTPS po certbocie z --redirect)
    location ~* \.(php|cgi|pl|py|sh)$ {
        return 403;
    }

    location / {
        proxy_pass http://127.0.0.1:%d;
        proxy_http_version 1.1;

        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        proxy_read_timeout 300s;
        proxy_connect_timeout 60s;
        proxy_send_timeout 300s;
    }
}
`, serverNameLine, port)
}

func certbotArgs(serverNames []string) []string {
	args := make([]string, 0, len(serverNames)*2)
	for _, d := range serverNames {
		args = append(args, "-d", d)
	}
	return args
}

func confFileName(primaryServerName string) string {
	// np. "example.com.conf" albo "api.example.com.conf"
	return primaryServerName + ".conf"
}

func isApexDomain(input string) (bool, string, error) {
	// Zwraca: czy to apex?, apex(eTLD+1), error
	etld1, err := publicsuffix.EffectiveTLDPlusOne(input)
	if err != nil {
		return false, "", err
	}
	return input == etld1, etld1, nil
}

func runCmd(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Env = os.Environ()
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}

// geteuid: działa na systemach unixowych
func geteuid() int {
	// os.Geteuid jest dostępne na Unix; na wszelki wypadek fallback.
	if fn := osGeteuid; fn != nil {
		return fn()
	}
	return 0
}

// wydzielone do zmiennej, żeby uniknąć build-tagów; na Windows zawsze 0
var osGeteuid func() int = getEUIDUnix

//go:build !windows
// +build !windows

func getEUIDUnix() int {
	return os.Geteuid()
}
