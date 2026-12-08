# Driftsätta ProWiki i Azure

Den här guiden sätter upp ProWiki i Azure med mallarna i
[`deploy/azure/`](../deploy/azure/) (Bicep) och arbetsflödet
[`azure-deploy.yml`](../.github/workflows/azure-deploy.yml), som driftsätter
automatiskt vid varje merge till `main`.

Arkitektur:

| Del | Azure-tjänst |
|---|---|
| Applikationen | Azure Container Apps (Consumption), 1 replik, HTTPS och egen domän ingår |
| Databas | Azure Database for PostgreSQL Flexible Server, med inbyggd point-in-time-återställning |
| Hemligheter | Key Vault (RBAC). Appen läser dem med en managed identity |
| Bilagor | Azure Files-share monterad i containern (`PROWIKI_STORAGE_DIR`) |
| Inloggning | Lokala konton, eller Entra ID via OIDC |
| Loggar och övervakning | Log Analytics och Application Insights, valfritt tillgänglighetstest med larm |
| Driftsättning | GitHub Actions med OIDC (federerad identitet, ingen hemlighet i GitHub) |

```mermaid
flowchart LR
  user[Användare] -->|HTTPS| app[Container App<br/>ProWiki]
  gh[GitHub Actions] -->|OIDC + Bicep| rg[(Resursgrupp)]
  app -->|managed identity| kv[Key Vault]
  app -->|TLS 5432| db[(PostgreSQL<br/>Flexible Server)]
  app -->|SMB| files[Azure Files<br/>bilagor]
  app --> logs[Log Analytics]
  ghcr[ghcr.io/clbi/prowiki] -->|image| app
```

Innehåll:

1. [Förberedelser](#1-förberedelser)
2. [Engångsuppsättning (bootstrap)](#2-engångsuppsättning-bootstrap)
3. [Lägg in hemligheter i Key Vault](#3-lägg-in-hemligheter-i-key-vault)
4. [Anpassa parametrarna](#4-anpassa-parametrarna)
5. [Första driftsättningen](#5-första-driftsättningen)
6. [Automatisk driftsättning från GitHub](#6-automatisk-driftsättning-från-github)
7. [Egen domän](#7-egen-domän)
8. [Inloggning med Entra ID](#8-inloggning-med-entra-id)
9. [Privat nätverk](#9-privat-nätverk)
10. [Drift: loggar, backup, uppgradering](#10-drift)
11. [Kostnad](#11-kostnad)

## 1. Förberedelser

Du behöver:

- En Azure-prenumeration och rollen **Owner** på den resursgrupp ProWiki ska
  ligga i (bara för steg 2, eftersom den skapar rolltilldelningar).
- [Azure CLI](https://learn.microsoft.com/cli/azure/install-azure-cli) 2.60
  eller senare. Bicep installeras med `az bicep install`. Azure Cloud Shell i
  portalen har båda och fungerar lika bra.
- Imagen `ghcr.io/clbi/prowiki` måste gå att hämta utan inloggning (paketet är
  publikt). Med en privat image, lägg den i Azure Container Registry och ge
  appens identitet rollen AcrPull.

Logga in och skapa resursgruppen. Exemplen använder Sweden Central:

```sh
az login
az account set --subscription "<prenumerationens namn eller id>"
az group create --name rg-prowiki-prod --location swedencentral
```

Resursnamnen byggs av `namePrefix` (standard `prowiki`) och `environmentName`
(standard `prod`). Vill du ha en testmiljö bredvid, använd en egen resursgrupp
och `environmentName=test`.

## 2. Engångsuppsättning (bootstrap)

`bootstrap.bicep` skapar det som kräver ägarbehörighet och som sedan aldrig
ändras: Key Vault, appens managed identity (som får läsa hemligheterna) och
GitHubs driftsättningsidentitet (som får Contributor på resursgruppen och litar
på GitHub-miljön `azure-prod` via OIDC).

```sh
az deployment group create \
  --resource-group rg-prowiki-prod \
  --template-file deploy/azure/bootstrap.bicep \
  --parameters environmentName=prod \
               keyVaultAdminObjectId=$(az ad signed-in-user show --query id -o tsv)
```

`keyVaultAdminObjectId` ger dig rollen Key Vault Secrets Officer så att du
kan lägga in hemligheter i nästa steg. Det kan ta någon minut innan rollen
gäller.

Notera utdata (`az deployment group show -g rg-prowiki-prod -n bootstrap
--query properties.outputs`):

| Utdata | Används till |
|---|---|
| `keyVaultName` | Steg 3 |
| `deployClientId` | GitHub-variabeln `AZURE_CLIENT_ID` |
| `tenantId`, `subscriptionId` | GitHub-variablerna `AZURE_TENANT_ID`, `AZURE_SUBSCRIPTION_ID` |

Key Vault har purge protection påslaget som standard: raderade hemligheter går
att återställa i 90 dagar, och valvet kan inte tömmas i förtid. Stäng av med
`keyVaultPurgeProtection=false` bara för testmiljöer.

## 3. Lägg in hemligheter i Key Vault

Två hemligheter krävs innan första driftsättningen:

```sh
KV=<keyVaultName från steg 2>

# Krypteringsnyckeln för lagrade tokens och hemligheter. Byt den aldrig:
# allt som redan är krypterat slutar då att gå att läsa.
az keyvault secret set --vault-name $KV --name prowiki-secret-key \
  --value "$(openssl rand -base64 32)" --output none

# Databasens administratörslösenord.
az keyvault secret set --vault-name $KV --name postgres-admin-password \
  --value "$(openssl rand -base64 30 | tr -d '/+=')" --output none
```

Mallen bygger själv anslutningssträngen och lägger den i Key Vault som
`database-url`. Containern läser alla hemligheter direkt från Key Vault, så
ingen hemlighet står i GitHub, i parameterfilerna eller i Container Apps
konfiguration.

Fler hemligheter, till exempel SMTP-lösenord eller AI-nycklar, lägger du in på
samma sätt och kopplar till en miljövariabel med `extraSecretEnv`:

```bicep
param extraSecretEnv = [
  { name: 'PROWIKI_SMTP_PASSWORD', secretName: 'smtp-password' }
]
```

De flesta av de inställningarna kan också göras av en superadmin i appen under
**Administration > Systeminställningar**. Där krypteras de med
`PROWIKI_SECRET_KEY`, och en miljövariabel som är satt låser fältet i appen.

## 4. Anpassa parametrarna

Redigera [`deploy/azure/prod.bicepparam`](../deploy/azure/prod.bicepparam).
Alla parametrar och deras standardvärden beskrivs i
[`main.bicep`](../deploy/azure/main.bicep). De viktigaste:

| Parameter | Standard | Beskrivning |
|---|---|---|
| `bootstrapAdminEmail` | | Första superadmin. Med lokala konton skrivs en engångslänk för att sätta lösenord i containerloggen. |
| `cpu`, `memory` | `0.5`, `1Gi` | Storlek per replik. Minnet måste vara 2 GiB per vCPU. |
| `minReplicas`, `maxReplicas` | `1`, `1` | Minst 1 så att bakgrundsjobb (återkommande uppgifter, sammanfattningar, synk) körs. Realtidsredigering håller rummen i en process, så fler repliker delar upp de som redigerar samma sida. |
| `postgresSkuName`, `postgresSkuTier` | `Standard_B1ms`, `Burstable` | Databasens storlek. |
| `postgresStorageGB` | `32` | Växer automatiskt vid behov. |
| `postgresBackupRetentionDays` | `7` | 7–35 dagar point-in-time-återställning. |
| `postgresGeoRedundantBackup` | `false` | Kopierar backuperna till parregionen. Kan bara väljas när servern skapas. |
| `postgresHighAvailability` | `false` | Standby i en annan zon (inte på Burstable). Dubblar databasens beräkningskostnad. |
| `privateNetworking` | `false` (`true` i `prod.bicepparam`) | Se [steg 9](#9-privat-nätverk). Kan bara väljas när miljön skapas. |
| `attachmentsOnAzureFiles` | `true` | Monterar en Azure Files-share på `/data/attachments`. |
| `attachmentStorage` | `local` | Sätter `PROWIKI_ATTACHMENT_STORAGE`. Tomt lämnar valet till en superadmin i appen (till exempel SharePoint). |
| `entraTenantId`, `entraClientId` | | Se [steg 8](#8-inloggning-med-entra-id). |
| `customDomainName` | | Se [steg 7](#7-egen-domän). |
| `availabilityTest`, `alertEmail` | `false`, | Testar `/readyz` var 5:e minut från två platser och mejlar vid fel. |

`attachmentStorage = 'local'` kräver en ProWiki-version med valbar lagring av
bilagor (lokal mapp, S3, SharePoint). Äldre versioner ignorerar variabeln och
sparar bilagor i databasen.

## 5. Första driftsättningen

Kör från din dator eller Cloud Shell, i repots rot:

```sh
az deployment group create \
  --resource-group rg-prowiki-prod \
  --parameters deploy/azure/prod.bicepparam
```

Det tar runt 10 minuter, mest för databasen. Kontrollera först vad som händer
med `az deployment group what-if` och samma argument.

Utdata `url` är adressen till ProWiki, till exempel
`https://ca-prowiki-prod.<slump>.swedencentral.azurecontainerapps.io`.

Första inloggningen med lokala konton: hämta engångslänken ur loggen.

```sh
az containerapp logs show -g rg-prowiki-prod -n ca-prowiki-prod --tail 200 \
  | grep -i "one-time link"
```

Länken gäller en gång och i 24 timmar; om den gått ut, starta om revisionen
(`az containerapp revision restart`) för att få en ny. Därefter bjuder du in fler användare under
**Administration > Användare**.

## 6. Automatisk driftsättning från GitHub

Arbetsflödet `Deploy to Azure` körs när `Release image` har byggt en ny image
från `main`, och kan också startas för hand under **Actions**. Det loggar in med
OIDC, driftsätter `deploy/azure/<miljö>.bicepparam` med imagen
`ghcr.io/clbi/prowiki:sha-<commit>` och väntar tills `/readyz` svarar.

Sätt upp det så här i GitHub-repot:

1. **Settings > Environments > New environment**: `azure-prod`. Lägg gärna till
   **Required reviewers** om varje produktionsdriftsättning ska godkännas.
2. **Settings > Secrets and variables > Actions > Variables**: lägg till

   | Variabel | Värde |
   |---|---|
   | `AZURE_CLIENT_ID` | `deployClientId` från steg 2 |
   | `AZURE_TENANT_ID` | `tenantId` från steg 2 |
   | `AZURE_SUBSCRIPTION_ID` | `subscriptionId` från steg 2 |
   | `AZURE_RESOURCE_GROUP` | `rg-prowiki-prod` |
   | `AZURE_ENVIRONMENT` | valfri, standard `prod` |

Inga hemligheter behövs i GitHub. Utan `AZURE_CLIENT_ID` hoppar arbetsflödet
över driftsättningen. Varje pull request som ändrar `deploy/azure/` bygger och
lintar mallarna i arbetsflödet `Azure Bicep`, utan att röra Azure.

Den federerade identiteten litar bara på jobb i GitHub-miljön `azure-prod` i
`clbi/ProWiki`. Byter du namn på repot eller miljön, kör om steg 2 med
`githubRepository` och `githubEnvironment`.

## 7. Egen domän

Container Apps ger ett gratis, automatiskt förnyat certifikat. Det krävs två
driftsättningar, eftersom certifikatet bara kan utfärdas när värdnamnet redan
är kopplat till appen.

1. Skapa DNS-poster hos din DNS-leverantör (exempel `wiki.example.com`):

   | Typ | Namn | Värde |
   |---|---|---|
   | CNAME | `wiki` | `defaultFqdn` från driftsättningens utdata |
   | TXT | `asuid.wiki` | `customDomainVerificationId` från utdata |

2. Sätt `customDomainName = 'wiki.example.com'` och driftsätt. Värdnamnet läggs
   till utan certifikat och ett hanterat certifikat beställs.
3. När certifikatet är klart (ett par minuter, se
   `az containerapp env certificate list -g rg-prowiki-prod -n cae-prowiki-prod`),
   sätt `customDomainCertificateBound = true` och driftsätt igen.

`PROWIKI_BASE_URL` följer domänen automatiskt. Kom ihåg att uppdatera
redirect-URI:n i Entra ID (steg 8) när domänen byts.

## 8. Inloggning med Entra ID

Det enklaste är att börja med lokala konton och lägga till Entra ID i appen
under **Administration > Systeminställningar > Inloggning**. Vill du låsa
konfigurationen i infrastrukturen i stället:

1. Registrera appen enligt [deployment.md, Microsoft Entra ID](deployment.md#microsoft-entra-id),
   med redirect-URI `https://<din domän>/auth/callback/entra`.
2. Lägg klienthemligheten i Key Vault:

   ```sh
   az keyvault secret set --vault-name $KV --name oidc-entra-client-secret \
     --value "<hemlighetens värde>" --output none
   ```

3. Sätt `entraTenantId` och `entraClientId` i parameterfilen och driftsätt.

Lokala konton stängs då av som standard. Vill du ha båda, lägg till
`{ name: 'PROWIKI_LOCAL_ACCOUNTS', value: 'true' }` i `extraEnv`. Klienthemligheter
i Entra går ut: lägg in den nya i Key Vault innan den gamla slutar gälla.
Container Apps läser om hemligheter från Key Vault inom 30 minuter, eller direkt
vid nästa driftsättning.

## 9. Privat nätverk

Med `privateNetworking = true` skapas ett VNet (`10.40.0.0/22` som standard)
med ett subnät för Container Apps och ett för PostgreSQL:

- Databasen får ingen publik adress och nås bara från VNet:et, via en privat
  DNS-zon.
- Lagringskontot för bilagor tar bara emot trafik från appens subnät.
- Appen är fortfarande nåbar från internet över HTTPS.

`prod.bicepparam` har privat nätverk påslaget. Utan privat nätverk har
databasen en publik adress med brandväggsregeln "tillåt Azure-tjänster", som
släpper in tjänster från alla Azure-kunder, och skyddas då av lösenord och TLS.
Det räcker för en testmiljö, men använd privat nätverk i produktion.

Valet görs när miljön skapas och kan inte ändras i efterhand för samma
Container Apps-miljö och databasserver. Att byta senare innebär en ny miljö och
en återställning av databasen till den nya servern.

## 10. Drift

**Loggar.** Containerns loggar (JSON) hamnar i Log Analytics-arbetsytan
`log-prowiki-prod`, tabellen `ContainerAppConsoleLogs_CL`. Direkt i terminalen:
`az containerapp logs show -g rg-prowiki-prod -n ca-prowiki-prod --follow`.

**Hälsa.** `/healthz` svarar när processen lever och `/readyz` när databasen
svarar. Container Apps använder dem som probes och startar om containern om den
slutar svara. Med `availabilityTest = true` testas `/readyz` utifrån och
`alertEmail` får ett mejl när båda testplatserna misslyckas.

**Backup av databasen.** PostgreSQL Flexible Server tar automatiska backuper
med point-in-time-återställning inom `postgresBackupRetentionDays`. Återställ
till en ny server i portalen (**Återställ**) eller med
`az postgres flexible-server restore`, och peka sedan `database-url` i Key
Vault till den nya servern. Öva gärna en gång.

**Backup av bilagor.** Azure Files-sharen har mjukradering i 14 dagar. Lägg till
[Azure Backup för filresurser](https://learn.microsoft.com/azure/backup/azure-file-share-backup-overview)
om du vill ha ögonblicksbilder över längre tid.

**Uppgradering.** Varje merge till `main` driftsätter en ny revision. ProWiki
kör databasmigreringar vid start, och Container Apps växlar trafik först när den
nya revisionen är redo. För att låsa en version: kör arbetsflödet för hand med
`image_tag`, till exempel `1.4.0`, eller sätt `imageTag` i parameterfilen och
ta bort automatiken (radera variabeln `AZURE_CLIENT_ID`).

**Återgå till en tidigare version.** Kör `Deploy to Azure` för hand med en
äldre `sha-<commit>`. Databasmigreringar rullas inte tillbaka, så en mycket
gammal version kan vägra starta mot en nyare databas.

**Byta databaslösenord.** Uppdatera `postgres-admin-password` i Key Vault och
driftsätt igen. Mallen sätter det nya lösenordet på servern och skriver om
`database-url`.

## 11. Kostnad

Uppskattning per månad i Sweden Central, i svenska kronor exklusive moms,
efter Azures listpriser (betala per användning) den 8 december 2026. Priserna
ändras, och reserverad kapacitet (1 eller 3 år) sänker databaskostnaden med
upp till runt 40–60 %. Räkna på din egen konfiguration i
[Azure Pricing Calculator](https://azure.microsoft.com/sv-se/pricing/calculator/).

| Del | Liten (10–50 användare) | Mellan (50–300 användare) |
|---|---|---|
| Profil | 0,5 vCPU / 1 GiB, B1ms, 32 GB, privat nät | 1 vCPU / 2 GiB, D2ds_v5, 128 GB, privat nät, tillgänglighetstest |
| Container Apps (1 replik dygnet runt) | 100–350 kr | 230–750 kr |
| PostgreSQL beräkning | 150 kr (B1ms) | 1 400 kr (D2ds_v5) |
| PostgreSQL lagring | ca 40 kr | ca 165 kr |
| Azure Files (bilagor) | ca 10 kr (10 GB) | ca 35 kr (50 GB) |
| Log Analytics | 0 kr (inom 5 GB fritt) | 0–150 kr |
| Tillgänglighetstest | – | ca 200 kr |
| Key Vault, privat DNS, certifikat | under 10 kr | under 15 kr |
| **Summa** | **ca 300–600 kr** | **ca 2 000–2 700 kr** |

Så här är siffrorna räknade:

- **Container Apps** debiteras per sekund för vCPU och minne. De första 180 000
  vCPU-sekunderna och 360 000 GiB-sekunderna per prenumeration och månad är
  gratis. En replik som inte hanterar anrop debiteras med ett lägre
  vilopris, så det lägre värdet gäller en wiki som mest står stilla och det
  högre en replik som arbetar hela tiden.
- **PostgreSQL** Burstable B1ms kostar 0,20 kr/timme och General Purpose D2ds_v5
  1,91 kr/timme. Burstable B2s (0,41 kr/timme, ca 300 kr/månad) är ett billigare
  steg mellan. Hög tillgänglighet dubblar beräkningskostnaden. Backup ingår upp
  till databasens lagringsstorlek; georedundant backup kostar extra.
- **Log Analytics**: de första 5 GB per månad och faktureringskonto är gratis.
- **Tillgänglighetstest** debiteras per körning: två platser var 5:e minut blir
  drygt 17 000 körningar per månad.
- HTTPS, hanterat certifikat för egen domän, VNet och managed identities kostar
  inget. Utgående trafik är gratis upp till 100 GB per månad.

Jämfört med Fly.io-demon kostar Azure mer, men databasen har point-in-time-
återställning, appen körs dygnet runt (så bakgrundsjobb inte pausar) och allt
ligger i en svensk region med Entra ID och Key Vault.
