# Driftsätta ProWiki på en egen Ubuntu-server

Den här guiden sätter upp ProWiki på en enda Ubuntu-server (24.04 LTS) med
Docker Compose och filerna i [`deploy/ubuntu/`](../deploy/ubuntu/). Det passar
en server i egen hall, en virtuell maskin hos en lokal leverantör eller en
billig VPS.

Arkitektur:

| Del | Lösning |
|---|---|
| Applikationen | ProWiki-containern (`ghcr.io/clbi/prowiki`) |
| Databas | PostgreSQL 16 i en container, data i `/opt/prowiki/data/postgres` |
| HTTPS | Caddy, som hämtar och förnyar Let's Encrypt-certifikat automatiskt |
| Bilagor | Mappen `/opt/prowiki/data/attachments` |
| Backup | `backup.sh` varje natt via en systemd-timer: databasdump och bilagor |
| Brandvägg | ufw: bara SSH, 80 och 443 öppna |

```mermaid
flowchart LR
  user[Användare] -->|HTTPS 443| caddy[Caddy]
  subgraph server[Ubuntu-server]
    caddy --> app[ProWiki :8080]
    app --> db[(PostgreSQL)]
    app --> files[/data/attachments/]
    timer[backup.sh varje natt] --> db
    timer --> files
  end
```

Innehåll:

1. [Server och DNS](#1-server-och-dns)
2. [Grundinstallation: uppdateringar, brandvägg, Docker](#2-grundinstallation)
3. [Installera ProWiki](#3-installera-prowiki)
4. [Starta och logga in](#4-starta-och-logga-in)
5. [Fler inställningar](#5-fler-inställningar)
6. [Internt nät utan publik DNS](#6-internt-nät-utan-publik-dns)
7. [Backup och återställning](#7-backup-och-återställning)
8. [Uppgradera](#8-uppgradera)
9. [Övervakning och felsökning](#9-övervakning-och-felsökning)

## 1. Server och DNS

**Storlek.** För 10–50 användare räcker 2 vCPU, 4 GB RAM och 40 GB SSD. För
50–300 användare, ta 4 vCPU, 8 GB RAM och 100 GB SSD. Lägg till utrymme för
bilagor och lokala backuper.

**DNS.** Skapa en A-post (och gärna AAAA för IPv6), till exempel
`wiki.example.com`, som pekar på serverns publika adress. Caddy behöver den för
att få ett certifikat. Portarna 80 och 443 måste nås från internet; öppna dem i
eventuell brandvägg eller router framför servern.

## 2. Grundinstallation

Logga in som en användare med `sudo`.

**Uppdateringar.** Installera alla uppdateringar och slå på automatiska
säkerhetsuppdateringar:

```sh
sudo apt update && sudo apt full-upgrade -y
sudo apt install -y unattended-upgrades
sudo dpkg-reconfigure -plow unattended-upgrades
```

**SSH.** Logga in med nyckel och stäng av lösenordsinloggning: sätt
`PasswordAuthentication no` i `/etc/ssh/sshd_config.d/50-local.conf` och kör
`sudo systemctl reload ssh`. Testa en ny inloggning innan du stänger den gamla.

**Brandvägg.** Öppna bara SSH, HTTP och HTTPS:

```sh
sudo ufw allow OpenSSH
sudo ufw allow 80/tcp
sudo ufw allow 443/tcp
sudo ufw allow 443/udp   # HTTP/3
sudo ufw enable
```

Docker skriver egna brandväggsregler för publicerade portar och går förbi ufw.
Därför publicerar Compose-filen bara Caddys portar 80 och 443; databasen och
ProWiki nås bara inifrån Dockers nätverk.

**Docker.** Installera Docker Engine och Compose från Dockers eget paketförråd,
enligt [Dockers instruktioner för Ubuntu](https://docs.docker.com/engine/install/ubuntu/):

```sh
sudo install -m 0755 -d /etc/apt/keyrings
sudo curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc
echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] \
  https://download.docker.com/linux/ubuntu $(. /etc/os-release && echo "$VERSION_CODENAME") stable" \
  | sudo tee /etc/apt/sources.list.d/docker.list > /dev/null
sudo apt update
sudo apt install -y docker-ce docker-ce-cli containerd.io docker-compose-plugin
sudo usermod -aG docker $USER   # logga ut och in igen
```

## 3. Installera ProWiki

Hämta filerna till `/opt/prowiki`:

```sh
sudo mkdir -p /opt/prowiki && sudo chown $USER: /opt/prowiki
cd /opt/prowiki
for f in compose.yaml Caddyfile .env.example backup.sh prowiki-backup.service prowiki-backup.timer; do
  curl -fsSLO https://raw.githubusercontent.com/clbi/ProWiki/main/deploy/ubuntu/$f
done
chmod +x backup.sh
```

Skapa mapparna. Bilagemappen ska ägas av användaren som ProWiki kör som i
containern (uid 65532):

```sh
mkdir -p data/postgres data/caddy
sudo install -d -o 65532 -g 65532 -m 750 data/attachments
```

Skapa `.env` med lösenord och nycklar:

```sh
cp .env.example .env
chmod 600 .env
sed -i "s|^POSTGRES_PASSWORD=.*|POSTGRES_PASSWORD=$(openssl rand -hex 24)|" .env
sed -i "s|^PROWIKI_SECRET_KEY=.*|PROWIKI_SECRET_KEY=$(openssl rand -base64 32)|" .env
nano .env   # sätt PROWIKI_DOMAIN, ACME_EMAIL, PROWIKI_BOOTSTRAP_ADMIN_EMAIL och PROWIKI_VERSION
```

Byt aldrig `PROWIKI_SECRET_KEY` efteråt: lagrade tokens och hemligheter är
krypterade med den. Spara en kopia av `.env` på ett säkert ställe, till exempel
i en lösenordshanterare. Utan den går backuperna inte att använda fullt ut.

`PROWIKI_ATTACHMENT_STORAGE=local` kräver en ProWiki-version med valbar lagring
av bilagor. Äldre versioner ignorerar variabeln och sparar bilagor i databasen,
vilket också fungerar och då ingår i databasdumpen.

## 4. Starta och logga in

```sh
cd /opt/prowiki
docker compose up -d
docker compose ps
```

Caddy hämtar certifikatet inom någon minut. Öppna `https://wiki.example.com`.

Första inloggningen med lokala konton: hämta engångslänken ur loggen.

```sh
docker compose logs prowiki | grep "one-time link"
```

Länken gäller en gång och i 24 timmar. Om den har gått ut, kör `docker compose
restart prowiki` för att få en ny. Bjud sedan in fler användare under
**Administration > Användare**.

Containrarna startar om av sig själva efter en omstart av servern
(`restart: unless-stopped`).

## 5. Fler inställningar

De flesta inställningar (e-post, Entra ID, Keycloak, AI-nycklar, lagring av
bilagor) kan en superadmin göra i appen under **Administration >
Systeminställningar**. Vill du hellre låsa dem i konfigurationen, skapa
`/opt/prowiki/prowiki.env` (`chmod 600`) med variablerna från
[README](../README.md#configuration) och [deployment.md](deployment.md), till
exempel:

```sh
PROWIKI_SMTP_HOST=smtp.example.com
PROWIKI_SMTP_PORT=587
PROWIKI_SMTP_USERNAME=prowiki@example.com
PROWIKI_SMTP_PASSWORD=...
PROWIKI_SMTP_FROM=ProWiki <prowiki@example.com>
```

Kör `docker compose up -d` för att läsa in ändringen.

## 6. Internt nät utan publik DNS

Om servern bara ska nås inom företagets nät kan Let's Encrypt inte validera
namnet. Välj ett av alternativen:

- **Eget certifikat** från företagets CA: lägg certifikat och nyckel i
  `/opt/prowiki/certs/`, montera mappen i Caddy-tjänsten
  (`- ./certs:/certs:ro`) och skriv `tls /certs/wiki.crt /certs/wiki.key`
  i Caddyfile-blocket.
- **Caddys interna CA**: skriv `tls internal` i Caddyfile-blocket. Webbläsarna
  litar inte på certifikatet förrän Caddys rotcertifikat
  (`data/caddy/data/caddy/pki/authorities/local/root.crt`) distribueras till
  klienterna.
- **DNS-validering** hos din DNS-leverantör, så att Let's Encrypt fungerar utan
  att servern nås utifrån. Det kräver en Caddy-build med leverantörens
  DNS-modul.

Begränsa då även brandväggen till det interna nätet, till exempel
`sudo ufw allow from 10.0.0.0/8 to any port 443 proto tcp` i stället för den
öppna regeln.

## 7. Backup och återställning

`backup.sh` gör en dump av databasen (`pg_dump`, custom-format) och ett
tar-arkiv av bilagorna i `/var/backups/prowiki`, och tar bort backuper äldre än
14 dagar. Slå på den nattliga körningen:

```sh
sudo cp /opt/prowiki/prowiki-backup.service /opt/prowiki/prowiki-backup.timer /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now prowiki-backup.timer
sudo systemctl start prowiki-backup.service   # testa en gång direkt
ls -lh /var/backups/prowiki
```

Ändra mapp, antal dagar eller installationskatalog i `prowiki-backup.service`
(`Environment=`). Se resultatet med `journalctl -u prowiki-backup`.

**Kopiera backuperna bort från servern.** En backup på samma disk skyddar inte
mot att servern går sönder eller krypteras av utpressningsprogram. Kopiera
`/var/backups/prowiki` varje natt till en annan plats, till exempel med
`rclone` till S3-kompatibel lagring eller med `restic`/`borg` till en
backupserver, och spara `.env` separat.

**Återställa** till en ny eller samma server, efter steg 1–3:

```sh
cd /opt/prowiki
docker compose up -d postgres
docker compose exec -T postgres pg_restore -U prowiki -d prowiki --clean --if-exists \
  < /var/backups/prowiki/prowiki-db-YYYYMMDD-HHMMSS.dump
sudo tar -C data -xzf /var/backups/prowiki/prowiki-attachments-YYYYMMDD-HHMMSS.tar.gz
sudo chown -R 65532:65532 data/attachments
docker compose up -d
```

Använd samma `PROWIKI_SECRET_KEY` som tidigare. Öva återställningen på en
testmaskin minst en gång.

## 8. Uppgradera

`PROWIKI_VERSION` i `.env` bestämmer vilken image som körs och måste vara satt.
Lås en version, till exempel `sha-<commit>` (hela commit-hashen från
`main`) eller `1.4.0`, och uppgradera när du väljer. `main` följer den
senaste versionen från `main`-grenen och passar bara för test.

```sh
cd /opt/prowiki
sudo systemctl start prowiki-backup.service   # backup först
nano .env                                      # ny PROWIKI_VERSION
docker compose pull
docker compose up -d
docker compose logs -f prowiki                 # migreringar körs vid start
```

Det blir ett kort avbrott medan containern byts. Databasmigreringar rullas inte
tillbaka; för att gå tillbaka, återställ backupen från före uppgraderingen.

**Uppdatera Postgres och Caddy.** `docker compose pull && docker compose up -d`
hämtar nya patchversioner av `postgres:16-alpine` och `caddy:2`. Byte av
huvudversion av PostgreSQL (till exempel 16 till 17) kräver dump och
återställning: ta en backup, sätt `POSTGRES_VERSION=17` i `.env`, flytta
`data/postgres` åt sidan, starta och återställ enligt steg 7.

## 9. Övervakning och felsökning

- **Status:** `docker compose ps` visar om alla tre containrarna kör.
- **Loggar:** `docker compose logs -f prowiki` (JSON) och
  `docker compose logs caddy` för certifikatproblem.
- **Hälsa:** `curl -fsS https://wiki.example.com/readyz` svarar
  `{"status":"ok"}` när ProWiki och databasen fungerar. Lägg in adressen i en
  extern övervakningstjänst (till exempel Uptime Kuma eller UptimeRobot) så får
  du larm när den slutar svara.
- **Disk:** håll koll på `df -h /opt /var/backups`. Databasen, bilagorna och
  backuperna växer över tid.
- **Certifikatet förnyas inte:** kontrollera att port 80 och 443 nås utifrån och
  att DNS pekar rätt, och läs Caddys logg.
