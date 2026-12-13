# Driftsätta ProWiki på Proxmox med databasen i Supabase

Den här guiden kör ProWiki i en virtuell maskin på en egen Proxmox-server, med
databasen kvar i Supabase (eller en annan hanterad PostgreSQL). Filerna finns i
[`deploy/proxmox/`](../deploy/proxmox/). Vill du ha databasen på samma server,
följ i stället [ubuntu.md](ubuntu.md).

Det finns två sätt att köra ProWiki i Proxmox:

- **VM med Docker Compose** (steg 1–9 nedan): beprövat, med Caddy eller
  Cloudflare Tunnel i samma Compose-fil.
- **OCI-imagen direkt som LXC** (Proxmox VE 9.1+, tech preview): ingen VM och
  ingen Docker, se [OCI-image direkt som LXC](#oci-image-direkt-som-lxc) längst ner.

| Del | Lösning |
|---|---|
| Server | En VM i Proxmox med Debian 12 eller Ubuntu 24.04 och Docker |
| Applikationen | ProWiki-containern (`ghcr.io/clbi/prowiki`) |
| Databas | Supabase via **session pooler** (port 5432, IPv4) |
| HTTPS | Caddy med Let's Encrypt, eller Cloudflare Tunnel utan öppna portar |
| Bilagor och backup | Mappen `/opt/prowiki/data/attachments`, som ingår i Proxmox backup av VM:en |
| Uppdateringar | `prowiki-update.timer` hämtar ny image från `main` var 5:e minut |

```mermaid
flowchart LR
  user[Användare] -->|HTTPS| edge[Caddy eller Cloudflare Tunnel]
  subgraph vm[VM i Proxmox]
    edge --> app[ProWiki :8080]
    app --> files[/data/attachments/]
    timer[prowiki-update.timer] -.->|docker compose pull| app
  end
  app -->|TLS, session pooler| db[(Supabase PostgreSQL)]
  ghcr[ghcr.io/clbi/prowiki:main] -.-> timer
```

Innehåll:

1. [VM eller LXC](#1-vm-eller-lxc)
2. [Skapa VM:en och installera Docker](#2-skapa-vmen-och-installera-docker)
3. [Förbered Supabase](#3-förbered-supabase)
4. [Installera ProWiki](#4-installera-prowiki)
5. [Nå ProWiki utifrån: Caddy eller Cloudflare Tunnel](#5-nå-prowiki-utifrån)
6. [Starta och logga in](#6-starta-och-logga-in)
7. [Automatiska uppdateringar](#7-automatiska-uppdateringar)
8. [Backup](#8-backup)
9. [Fallgropar](#9-fallgropar)
10. [OCI-image direkt som LXC](#oci-image-direkt-som-lxc)

## 1. VM eller LXC

Använd en **VM**. Docker i en LXC-container fungerar (med `nesting=1` och
`keyctl=1`), men Proxmox rekommenderar VM för Docker, och uppgraderingar av
Proxmox eller kärnan kan då och då bryta Docker i LXC. En VM kostar bara några
hundra MB extra minne.

**Storlek.** Databasen ligger i Supabase, så VM:en blir liten: 2 vCPU, 2 GB RAM
och 20 GB disk räcker för de flesta. Lägg till utrymme för bilagor och
ProWikis egna backuper.

## 2. Skapa VM:en och installera Docker

1. Ladda upp en ISO för Debian 12 eller Ubuntu Server 24.04 under
   **local > ISO Images** (eller använd en cloud-init-mall).
2. **Create VM**: CPU-typ `host`, 2 kärnor, 2048 MB minne, disk 20 GB på
   `virtio-scsi`, nätverk `virtio` på din brygga (`vmbr0`). Kryssa i
   **Qemu Agent**.
3. Installera OS:et med SSH-server. Ge VM:en en fast IP-adress eller en
   DHCP-reservation i routern.
4. Inne i VM:en:

```sh
sudo apt update && sudo apt full-upgrade -y
sudo apt install -y qemu-guest-agent unattended-upgrades curl
sudo systemctl enable --now qemu-guest-agent
sudo dpkg-reconfigure -plow unattended-upgrades
```

Installera Docker Engine och Compose enligt
[Dockers instruktioner](https://docs.docker.com/engine/install/) för ditt OS,
eller med Dockers skript:

```sh
curl -fsSL https://get.docker.com | sudo sh
sudo usermod -aG docker $USER   # logga ut och in igen
```

## 3. Förbered Supabase

ProWiki lägger sina tabeller i ett eget schema (`prowiki`) och kör migreringar
själv vid start. Använd en egen databasroll i stället för `postgres`.

**Har du redan en ProWiki-databas i Supabase** (från en tidigare installation)
finns rollen redan. Hoppa till *Anslutningssträng* och läs
[fallgropen om två installationer](#två-installationer-mot-samma-schema).

**Ny databas.** Kör i Supabase **SQL Editor**:

```sql
CREATE ROLE prowiki LOGIN PASSWORD 'ett-långt-slumpat-lösenord';
GRANT prowiki TO postgres;                     -- behövs på Supabase PG 17
GRANT CREATE ON DATABASE postgres TO prowiki;  -- ProWiki kör CREATE SCHEMA IF NOT EXISTS
CREATE SCHEMA prowiki AUTHORIZATION prowiki;
ALTER ROLE prowiki SET search_path = prowiki;  -- extra säkerhet via poolern
```

Välj ett lösenord med bara bokstäver och siffror, så slipper du URL-koda det.

**Anslutningssträng.** Klicka **Connect** i Supabase och välj **Session
pooler**. Den ser ut ungefär så här (värdnamnet varierar, kopiera ditt eget):

```text
postgres://postgres.<project-ref>:[YOUR-PASSWORD]@aws-0-eu-north-1.pooler.supabase.com:5432/postgres
```

Byt `postgres.` mot din roll, `prowiki.`, sätt in lösenordet och lägg till
`?sslmode=require&pool_max_conns=5`:

```text
postgres://prowiki.<project-ref>:LÖSENORD@aws-0-eu-north-1.pooler.supabase.com:5432/postgres?sslmode=require&pool_max_conns=5
```

Varför session pooler:

- **Direktanslutningen** (`db.<ref>.supabase.co`) nås bara över IPv6. De flesta
  hemma- och kontorsnät har bara IPv4, och då går den inte att nå.
- **Transaction pooler** (port 6543) fungerar inte: ProWiki använder prepared
  statements och sessionsfunktioner som advisory locks.
- `pool_max_conns=5` håller ProWiki under poolerns gräns för antal
  anslutningar på de mindre Supabase-planerna.

## 4. Installera ProWiki

```sh
sudo mkdir -p /opt/prowiki && sudo chown $USER: /opt/prowiki
cd /opt/prowiki
for f in compose.yaml Caddyfile .env.example update.sh prowiki-update.service prowiki-update.timer; do
  curl -fsSLO https://raw.githubusercontent.com/clbi/ProWiki/main/deploy/proxmox/$f
done
chmod +x update.sh
mkdir -p data/caddy
sudo install -d -o 65532 -g 65532 -m 750 data/attachments   # ProWiki kör som uid 65532
cp .env.example .env && chmod 600 .env
sed -i "s|^PROWIKI_SECRET_KEY=.*|PROWIKI_SECRET_KEY=$(openssl rand -base64 32)|" .env
nano .env
```

Fyll i i `.env`:

| Variabel | Värde |
|---|---|
| `PROWIKI_DATABASE_URL` | Anslutningssträngen från steg 3 |
| `PROWIKI_DATABASE_SCHEMA` | `prowiki`, eller ett nytt namn för att börja tomt |
| `PROWIKI_SECRET_KEY` | Genererad ovan. Byt den aldrig och spara en kopia i en lösenordshanterare |
| `PROWIKI_DOMAIN` | Det publika namnet, till exempel `wiki.example.com` |
| `PROWIKI_BOOTSTRAP_ADMIN_EMAIL` | Din e-post; den blir superadmin |
| `COMPOSE_PROFILES` | `caddy` eller `tunnel`, se nästa steg |
| `PROWIKI_VERSION` | `main` för automatiska uppdateringar, eller en låst tagg |

Övriga inställningar (e-post, Entra ID, AI-nycklar, lagring av bilagor,
backup) gör en superadmin i appen under **Administration >
Systeminställningar**. Vill du låsa dem i konfigurationen, lägg variablerna i
`/opt/prowiki/prowiki.env` (se [README](../README.md#configuration)).

## 5. Nå ProWiki utifrån

Välj ett av två sätt och sätt `COMPOSE_PROFILES` därefter.

### Cloudflare Tunnel (`COMPOSE_PROFILES=tunnel`), rekommenderas hemma

Inga öppna portar i routern, fungerar bakom CGNAT och utan fast IP, och
Cloudflare sköter certifikatet. Domänen måste ha sin DNS hos Cloudflare.

1. I Cloudflare: **Zero Trust > Networks > Tunnels > Create a tunnel**, typ
   *Cloudflared*. Kopiera token ur installationskommandot (strängen efter
   `--token`) till `CLOUDFLARE_TUNNEL_TOKEN` i `.env`.
2. Under **Public Hostname**: hostname `wiki.example.com`, service
   `HTTP` och `prowiki:8080`.

Vill du begränsa vem som når sidan, lägg en **Cloudflare Access**-policy
framför hostnamet.

### Caddy (`COMPOSE_PROFILES=caddy`)

Caddy hämtar och förnyar ett Let's Encrypt-certifikat automatiskt.

1. Skapa en A-post för `wiki.example.com` mot din publika IP (dynamisk DNS
   fungerar).
2. Vidarebefordra TCP 80 och 443 (och gärna UDP 443) i routern till VM:ens IP.
3. Sätt `ACME_EMAIL` i `.env`.

Bara Caddys portar publiceras. ProWiki själv lyssnar på `127.0.0.1:18080` på
VM:en, så att du kan testa med `curl http://127.0.0.1:18080/readyz`. Sätt
`PROWIKI_LAN_PORT=8080` om du vill nå den direkt på det lokala nätet utan HTTPS.

## 6. Starta och logga in

```sh
cd /opt/prowiki
docker compose up -d
docker compose ps
docker compose logs -f prowiki    # migreringar körs vid första start
```

Med en ny databas skriver ProWiki en engångslänk för att sätta adminlösenordet:

```sh
docker compose logs prowiki | grep "one-time link"
```

Länken gäller i 24 timmar; `docker compose restart prowiki` ger en ny. Kör du
mot en befintlig databas loggar du in med de konton som redan finns.

## 7. Automatiska uppdateringar

Varje merge till `main` på GitHub bygger en ny image `ghcr.io/clbi/prowiki:main`
(arbetsflödet *Release*, några minuter). Med `PROWIKI_VERSION=main` och timern
nedan hämtar VM:en den inom fem minuter och startar om ProWiki. Bara
containrar vars image har ändrats startas om, så oftast händer ingenting.

```sh
sudo cp /opt/prowiki/prowiki-update.service /opt/prowiki/prowiki-update.timer /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now prowiki-update.timer
systemctl list-timers prowiki-update.timer
journalctl -u prowiki-update -n 20     # vad senaste körningen gjorde
```

Versionen som kör syns längst ner på startsidan (version, commit och byggtid).

Att tänka på:

- En uppdatering ger ett avbrott på några sekunder medan containern byts.
- Migreringar körs vid start och rullas inte tillbaka. Ett fel på `main` når
  servern direkt. Vill du styra själv, sätt `PROWIKI_VERSION=sha-<hela
  commit-hashen>`, stäng av timern (`sudo systemctl disable --now
  prowiki-update.timer`) och uppgradera med `./update.sh` när du vill.
- Timern uppdaterar också Caddy och cloudflared till nya patchversioner.

## 8. Backup

- **Databasen:** slå på ProWikis egen krypterade backup under
  **Administration > Systeminställningar > Backups** med målet *server
  folder* (lagringen `local`). Den sparar hela schemat och alla bilagor i
  `/opt/prowiki/data/attachments/backups/`. Spara lösenfrasen och
  `PROWIKI_SECRET_KEY` utanför ProWiki. Se [backup.md](backup.md).
- **VM:en:** schemalägg backup i Proxmox (**Datacenter > Backup**, helst till
  Proxmox Backup Server eller en NAS). Då följer både bilagorna och ProWikis
  backupfiler med till en annan disk.
- Supabase tar dagliga backuper på betalplanerna, men inte på gratisplanen,
  och de går inte att flytta någon annanstans. ProWikis backup är den du
  själv kontrollerar.

## 9. Fallgropar

### Två installationer mot samma schema

Om du pekar Proxmox-installationen på samma Supabase-schema som en annan
ProWiki delar de all data. Bakgrundsjobb körs
inte dubbelt, men:

- **Samredigering** fungerar bara mellan användare på samma installation;
  två personer på olika installationer kan skriva över varandra.
- **Länkar i e-post** pekar på den installation som skickade dem.
- **Bilagor** i `local`-lagringen finns bara på en av servrarna. Använd `db`
  eller `s3` om båda ska se dem.
- **`PROWIKI_SECRET_KEY` måste vara densamma.** Annars kan den nya
  installationen inte läsa sparade lösenord och nycklar (SMTP, AI, OIDC,
  issue-synk, backup-lösenfras); de måste då anges på nytt i appen.

Kör därför bara en installation mot ett schema i taget. Antingen flyttar du
över: stoppa den gamla och peka den nya på samma schema. Eller börja om på
ett nytt schema, till exempel `PROWIKI_DATABASE_SCHEMA=prowiki_home`.

### Övrigt

- **`connection refused` eller timeout mot `db.<ref>.supabase.co`:** du
  använder direktanslutningen utan IPv6. Byt till session pooler.
- **`prepared statement ... already exists`:** du använder transaction
  pooler (port 6543). Byt till port 5432 på session pooler.
- **`password authentication failed`:** användarnamnet via poolern ska vara
  `prowiki.<project-ref>`, inte bara `prowiki`. Specialtecken i lösenordet
  måste URL-kodas.
- **`permission denied for database postgres`:** rollen saknar
  `GRANT CREATE ON DATABASE postgres TO prowiki`.
- **Supabase gratisplan pausar projekt** efter en tids inaktivitet. ProWiki
  frågar databasen varje minut, men håll koll på e-post från Supabase.
- **Fördröjning:** välj Supabase-region nära servern (till exempel
  `eu-north-1` i Stockholm för en server i Sverige). Varje sidvisning gör
  flera databasanrop.
- **Bilagemappen** måste ägas av uid 65532, annars misslyckas uppladdningar.
- **Klientens IP-adress** i säkerhetsloggen kommer rätt både via Caddy och
  Cloudflare Tunnel utan extra inställningar.

## OCI-image direkt som LXC

Från Proxmox VE 9.1 kan Proxmox hämta en OCI-image (Docker-image) från ett
register och köra den som en LXC, en så kallad *application container*. Det är
en **tech preview**, så räkna med att detaljer kan ändras mellan
Proxmox-versioner. Det sparar en VM och Docker, men har några skillnader:

- Det går inte att byta image i en befintlig container. En uppdatering betyder
  att containern skapas om från den nya imagen.
- Det finns ingen Compose. Caddy eller cloudflared blir en egen LXC.
- Containern har inget skal (ProWikis image innehåller bara programmet), så
  `pct enter` fungerar inte. Utdata syns i containerns konsol.
- vzdump tar inte med bind mounts. Datamappen på värden behöver egen backup.

Skriptet [`deploy/proxmox/oci/prowiki-oci.sh`](../deploy/proxmox/oci/prowiki-oci.sh)
sköter allt detta på Proxmox-värden: det hämtar imagen, skapar containern med
din konfiguration och skapar om den när `main` har fått en ny image.

### Förbered värden

Kör som root på Proxmox-värden (9.1 eller senare, `pveversion`):

```sh
apt install -y skopeo curl
mkdir -p /etc/prowiki && chmod 700 /etc/prowiki
base=https://raw.githubusercontent.com/clbi/ProWiki/main/deploy/proxmox/oci
curl -fsSL -o /usr/local/sbin/prowiki-oci.sh $base/prowiki-oci.sh
chmod +x /usr/local/sbin/prowiki-oci.sh
curl -fsSL -o /etc/prowiki/oci.conf $base/oci.conf.example
curl -fsSL -o /etc/prowiki/prowiki.env $base/prowiki.env.example
chmod 600 /etc/prowiki/prowiki.env
for f in prowiki-oci.service prowiki-oci.timer; do
  curl -fsSL -o /etc/systemd/system/$f $base/$f
done
```

### Konfigurera

`/etc/prowiki/oci.conf` beskriver containern:

| Inställning | Betydelse |
|---|---|
| `CTID` | Ett ledigt container-id, till exempel `210`. Skriptet förstör och skapar om just den containern, och vägrar om den har ett annat värdnamn än `CT_HOSTNAME`. |
| `TEMPLATE_STORAGE` | Lagring med innehållstypen *Container template*, oftast `local` |
| `ROOTFS_STORAGE` | Lagring för containerns disk, oftast `local-lvm` |
| `BRIDGE`, `HWADDR`, `IP` | Nätverk. Behåll den fasta MAC-adressen och lägg en DHCP-reservation i routern, eller sätt en statisk `IP` med `GATEWAY`. |
| `DATA_DIR` | Mapp på värden som monteras som `/data`, för bilagor och ProWikis egna backuper. Lämna tom om bilagorna ska ligga i databasen. |

`/etc/prowiki/prowiki.env` innehåller miljövariablerna för ProWiki, en
`KEY=value` per rad: Supabase-URL:en från [steg 3](#3-förbered-supabase),
`PROWIKI_SECRET_KEY` (`openssl rand -base64 32`), `PROWIKI_BASE_URL` med den
publika adressen och `PROWIKI_ATTACHMENT_STORAGE`. Tomma värden hoppas över.
Skriptet skriver dem som `lxc.environment.runtime` i containerns konfiguration;
de syns därför för Proxmox-administratörer under **Options**.

Med `PROWIKI_ATTACHMENT_STORAGE=db` ligger allt i Supabase och containern
har inget eget tillstånd. Med `local` hamnar filerna i `DATA_DIR`, som skriptet
ger ägaren 165532 (ProWikis uid 65532 i en oprivilegierad container).

### Starta

```sh
/usr/local/sbin/prowiki-oci.sh
```

Första körningen hämtar imagen (**local > CT Templates**), skapar containern,
startar den och väntar tills `/readyz` svarar. Adressen skrivs ut, till
exempel `http://192.168.1.50:8080`.

### Automatiska uppdateringar

```sh
systemctl daemon-reload
systemctl enable --now prowiki-oci.timer
journalctl -u prowiki-oci -n 30
```

Timern kör skriptet var tionde minut. Det frågar registret efter imagens
digest med `skopeo` och gör ingenting om den är oförändrad. När `main` har
fått en ny image hämtar skriptet den, stoppar och förstör den gamla
containern och skapar en ny med samma id, MAC-adress, mount och miljö. Det
ger ungefär en halv minuts avbrott. `prowiki-oci.sh --force` skapar om
containern direkt, till exempel efter en ändring i `prowiki.env`.

Vill du låsa en version, sätt `IMAGE=ghcr.io/clbi/prowiki:sha-<commit>` i
`oci.conf`.

### HTTPS: Cloudflare Tunnel som egen LXC

cloudflared finns också som OCI-image och kan köras på samma sätt:

1. Skapa en tunnel i Cloudflare (**Zero Trust > Networks > Tunnels**) och
   kopiera token.
2. Under **local > CT Templates > Pull from OCI Registry**, hämta
   `docker.io/cloudflare/cloudflared:latest`.
3. Skapa en container från den (**Create CT**, välj imagen som mall,
   nätverk `vmbr0` med DHCP).
4. Under containerns **Options**: sätt *Entrypoint* till
   `cloudflared --no-autoupdate tunnel run` och lägg till miljövariabeln
   `TUNNEL_TOKEN=<din token>`. Starta containern.
5. Ge tunneln hostnamet `wiki.example.com` med servicen
   `http://<ProWiki-containerns IP>:8080`.

ProWiki läser klientens IP-adress ur `X-Forwarded-For` från tunneln, eftersom
cloudflared ansluter från en privat adress. Alternativet är en vanlig
Debian-LXC med Caddy och portarna 80/443 vidarebefordrade dit.

### Om något går fel

- **`pull failed`:** kontrollera att `TEMPLATE_STORAGE` har innehållstypen
  *Container template* och att värden når `ghcr.io`.
- **`did not answer /readyz`:** öppna containerns konsol i webbgränssnittet.
  Oftast är det databas-URL:en (se fallgroparna ovan) eller ett saknat
  `PROWIKI_SECRET_KEY`.
- **Uppladdningar misslyckas med `local`:** kontrollera att `DATA_DIR` ägs av
  `165532:165532` på värden.
