# nginx-provision

**nginx-provision** to narzędzie CLI w Go, które automatycznie:
- Tworzy konfigurację **reverse proxy** w Nginx dla podanej domeny/subdomeny.
- Sprawdza konfigurację (`nginx -t`), a jeśli jest poprawna — przeładowuje Nginx.
- Uruchamia **Certbota** w trybie `--nginx` do uzyskania certyfikatu SSL.
- Dla domeny głównej dodaje `www`, a dla subdomeny — nie dodaje `www`.
- Tworzy backup istniejącej konfiguracji (chyba że użyjesz `-force`).

---

## Wymagania

- **Ubuntu/Debian** lub inny system z Nginx w układzie `sites-available` / `sites-enabled`.
- **Go 1.22+**
- Zainstalowany Nginx:
  ```bash
  sudo apt install nginx
  ```
- Zainstalowany Certbot z wtyczką Nginx:
  ```bash
  sudo apt install certbot python3-certbot-nginx
  ```
- Uprawnienia roota (sudo) do modyfikowania `/etc/nginx` i reloadu usługi.

---

## Instalacja

Pobierz repozytorium i zbuduj binarkę:

```bash
git clone https://github.com/twoj-user/nginx-provision.git
cd nginx-provision

go mod tidy
go build -o nginx-provision
```

Jeżeli chcesz zbudować **statyczną binarkę** zoptymalizowaną na Linux:

```bash
GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o nginx-provision
```

---

## Użycie

Podstawowe uruchomienie (wymaga sudo):

```bash
sudo ./nginx-provision -domain example.com -port 3000
```

Przykłady:

- **Domena główna** (doda również `www.example.com`):
  ```bash
  sudo ./nginx-provision -domain example.com -port 3000
  ```

- **Subdomena** (tylko `api.example.com`):
  ```bash
  sudo ./nginx-provision -domain api.example.com -port 4000
  ```

---

## Dostępne opcje

| Flaga             | Opis |
|-------------------|------|
| `-domain`         | Domena lub subdomena (wymagane) |
| `-port`           | Lokalny port aplikacji (domyślnie `3000`) |
| `-nginx-dir`      | Katalog z konfiguracją Nginx (`/etc/nginx`) |
| `-dry-run`        | Pokaż co zostanie zrobione bez wprowadzania zmian |
| `-skip-certbot`   | Pomiń uruchamianie Certbota |
| `-force`          | Nadpisz istniejącą konfigurację (tworzy backup) |

---

## Przykładowe użycie `dry-run`

```bash
./nginx-provision -domain subomain.example.com -port 5000 -dry-run
```

Wynik:
- Wyświetli konfigurację, jaka zostanie zapisana.
- Pokaże polecenia, jakie byłyby wykonane (`nginx -t`, reload, certbot).

---

## Licencja

MIT
