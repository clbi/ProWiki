# Driftsätta ProWiki i AWS

Den här guiden sätter upp ProWiki i AWS med Terraform-konfigurationen i
[`deploy/aws/`](../deploy/aws/) och arbetsflödet
[`aws-deploy.yml`](../.github/workflows/aws-deploy.yml), som rullar ut varje ny
image från `main`.

Arkitektur:

| Del | AWS-tjänst |
|---|---|
| Applikationen | ECS på Fargate, 1 task |
| Inkommande trafik | Application Load Balancer med gratis ACM-certifikat (HTTPS) |
| Databas | RDS for PostgreSQL med automatiska backuper och point-in-time-återställning |
| Hemligheter | Secrets Manager. Databaslösenordet och `PROWIKI_SECRET_KEY` hamnar aldrig i Terraform-state |
| Bilagor | S3-bucket med versionshantering |
| Inloggning | Lokala konton, eller Entra ID via OIDC |
| Loggar och larm | CloudWatch Logs, larm via e-post när ingen frisk task finns |
| Driftsättning | GitHub Actions med OIDC (en roll som bara får byta image på tjänsten) |

```mermaid
flowchart LR
  user[Användare] -->|HTTPS| alb[Load balancer<br/>ACM-certifikat]
  alb --> task[ECS Fargate<br/>ProWiki]
  task -->|TLS 5432| rds[(RDS PostgreSQL)]
  task --> s3[S3<br/>bilagor]
  task -.->|vid start| sm[Secrets Manager]
  task --> cw[CloudWatch Logs]
  gh[GitHub Actions] -->|OIDC| task
  ghcr[ghcr.io/clbi/prowiki] -->|image| task
```

Innehåll:

1. [Förberedelser](#1-förberedelser)
2. [Bucket för Terraform-state](#2-bucket-för-terraform-state)
3. [Anpassa variablerna](#3-anpassa-variablerna)
4. [Första driftsättningen](#4-första-driftsättningen)
5. [Automatisk driftsättning från GitHub](#5-automatisk-driftsättning-från-github)
6. [Egen domän och HTTPS](#6-egen-domän-och-https)
7. [Inloggning med Entra ID](#7-inloggning-med-entra-id)
8. [Nätverk](#8-nätverk)
9. [Drift: loggar, backup, uppgradering](#9-drift)
10. [Kostnad](#10-kostnad)

## 1. Förberedelser

Du behöver:

- Ett AWS-konto och en användare eller SSO-roll med administratörsrättigheter
  (Terraform skapar VPC, IAM-roller, RDS med mera).
- [Terraform](https://developer.hashicorp.com/terraform/install) 1.11 eller
  senare, och [AWS CLI v2](https://docs.aws.amazon.com/cli/latest/userguide/getting-started-install.html).
- Imagen `ghcr.io/clbi/prowiki` måste vara publik (det är den). Med en privat
  image, lägg den i ECR.

Logga in och kontrollera kontot:

```sh
aws configure sso        # eller aws configure
aws sts get-caller-identity
```

Exemplen använder Stockholm, `eu-north-1`.

## 2. Bucket för Terraform-state

Terraform sparar state i en S3-bucket. State innehåller S3-användarens
åtkomstnyckel för bilagor (men inte databaslösenordet eller
`PROWIKI_SECRET_KEY`), så bucketen ska vara privat och krypterad:

```sh
ACCOUNT=$(aws sts get-caller-identity --query Account --output text)
BUCKET=prowiki-tfstate-$ACCOUNT
aws s3api create-bucket --bucket $BUCKET --region eu-north-1 \
  --create-bucket-configuration LocationConstraint=eu-north-1
aws s3api put-bucket-versioning --bucket $BUCKET \
  --versioning-configuration Status=Enabled
aws s3api put-public-access-block --bucket $BUCKET \
  --public-access-block-configuration BlockPublicAcls=true,IgnorePublicAcls=true,BlockPublicPolicy=true,RestrictPublicBuckets=true
```

Kopiera `deploy/aws/backend.hcl.example` till `deploy/aws/backend.hcl` och fyll
i bucketens namn. `backend.hcl` checkas inte in.

## 3. Anpassa variablerna

Redigera [`deploy/aws/prod.tfvars`](../deploy/aws/prod.tfvars). Alla variabler
och standardvärden beskrivs i [`variables.tf`](../deploy/aws/variables.tf). De
viktigaste:

| Variabel | Standard | Beskrivning |
|---|---|---|
| `bootstrap_admin_email` | | Första superadmin. Med lokala konton skrivs en engångslänk för att sätta lösenord i loggen. |
| `cpu`, `memory` | `512`, `1024` | Storlek per task (512 = 0,5 vCPU, MiB minne). |
| `desired_count` | `1` | Realtidsredigering håller rummen i en process, så fler tasks delar upp de som redigerar samma sida. |
| `db_instance_class` | `db.t4g.micro` | Databasens storlek. `db.t4g.small` är nästa steg, `db.m7g.large` för produktion med många användare. |
| `db_storage_gb`, `db_max_storage_gb` | `20`, `100` | Lagringen växer automatiskt upp till taket. |
| `db_multi_az` | `false` | Standby i en annan zon. Dubblar databaskostnaden. |
| `db_backup_retention_days` | `7` | 1–35 dagar point-in-time-återställning. |
| `nat_gateway` | `false` | Se [steg 8](#8-nätverk). |
| `domain_name`, `route53_zone_id` | | Se [steg 6](#6-egen-domän-och-https). Utan domän blir det bara HTTP, vilket bara duger för test. |
| `attachments_in_s3` | `true` | Bilagor i S3 i stället för i databasen. |
| `alert_email` | | Får ett mejl när ProWiki inte har någon frisk task. |
| `create_github_oidc_provider` | `true` | Sätt `false` om kontot redan har GitHubs OIDC-provider. |

Fler inställningar (SMTP, AI-nycklar) sätts med `extra_env`, eller med
`extra_secret_env` för hemligheter i Secrets Manager. De flesta kan också göras
av en superadmin i appen under **Administration > Systeminställningar**.

## 4. Första driftsättningen

```sh
cd deploy/aws
terraform init -backend-config=backend.hcl
terraform plan -var-file=prod.tfvars
terraform apply -var-file=prod.tfvars
```

Det tar runt 15 minuter, mest för databasen. Utdata `url` är adressen till
ProWiki.

Första inloggningen med lokala konton: hämta engångslänken ur loggen.

```sh
aws logs tail /ecs/prowiki-prod --since 30m | grep "one-time link"
```

Länken gäller en gång och i 24 timmar. Om den har gått ut, starta om tjänsten
med `aws ecs update-service --cluster prowiki-prod --service prowiki-prod
--force-new-deployment`.

## 5. Automatisk driftsättning från GitHub

Arbetsflödet `Deploy to AWS` körs när `Release image` har byggt en ny image
från `main`, och kan startas för hand under **Actions**. Det loggar in med OIDC,
tar den senaste task-definitionen, byter till imagen
`ghcr.io/clbi/prowiki:sha-<commit>`, registrerar den och väntar tills tjänsten
är stabil bakom load balancern. Om den nya versionen aldrig blir frisk rullar
ECS tillbaka till den förra och arbetsflödet blir rött.

GitHub-rollen får bara registrera task-definitioner och uppdatera just den här
tjänsten. Ändringar i infrastrukturen görs alltid med `terraform apply` av en
person.

Sätt upp det så här i GitHub-repot:

1. **Settings > Environments > New environment**: `aws-prod`. Lägg gärna till
   **Required reviewers**.
2. **Settings > Secrets and variables > Actions > Variables**: lägg till
   värdena från `terraform output github_variables`:

   | Variabel | Värde |
   |---|---|
   | `AWS_ROLE_ARN` | rollen för GitHub-driftsättning |
   | `AWS_REGION` | `eu-north-1` |
   | `AWS_ECS_CLUSTER` | `prowiki-prod` |
   | `AWS_ECS_SERVICE` | `prowiki-prod` |
   | `AWS_ENVIRONMENT` | valfri, standard `prod` |

Utan `AWS_ROLE_ARN` hoppar arbetsflödet över driftsättningen. Varje pull
request som ändrar `deploy/aws/` kontrollerar formatering och validerar
konfigurationen i arbetsflödet `AWS Terraform`, utan att röra AWS.

**När du ändrar inställningar med Terraform** (miljövariabler, storlek) skapar
Terraform en ny revision av task-definitionen, men låter tjänsten vara så att
den inte byter tillbaka till en gammal image. Kör `Deploy to AWS` för hand
efteråt så rullas ändringen ut med den aktuella imagen.

## 6. Egen domän och HTTPS

Sätt `domain_name = "wiki.example.com"`. Terraform beställer ett gratis
certifikat i ACM, som förnyas automatiskt, och HTTP omdirigeras till HTTPS.

- **Domänen ligger i Route 53:** sätt även `route53_zone_id`. Terraform skapar
  både valideringsposten och aliasposten mot load balancern.
- **Domänen ligger hos en annan DNS-leverantör:** kör `terraform apply`. Det
  väntar på att certifikatet valideras. Lägg under tiden in posterna från
  `terraform output certificate_validation_records` och en CNAME från
  `wiki.example.com` till `terraform output load_balancer_dns_name`. Apply
  fortsätter när DNS har slagit igenom.

`PROWIKI_BASE_URL` följer domänen automatiskt. Kör `Deploy to AWS` efteråt (se
steg 5).

## 7. Inloggning med Entra ID

Det enklaste är att börja med lokala konton och lägga till Entra ID i appen
under **Administration > Systeminställningar > Inloggning**. Vill du låsa det i
infrastrukturen:

1. Registrera appen enligt [deployment.md, Microsoft Entra ID](deployment.md#microsoft-entra-id),
   med redirect-URI `https://<din domän>/auth/callback/entra`.
2. Lägg klienthemligheten i Secrets Manager:

   ```sh
   aws secretsmanager create-secret --name prowiki-prod/entra-client-secret \
     --secret-string "<hemlighetens värde>" --query ARN --output text
   ```

3. Sätt `entra_tenant_id`, `entra_client_id` och `entra_client_secret_arn`, kör
   `terraform apply` och sedan `Deploy to AWS`.

Lokala konton stängs då av. Vill du ha båda, sätt
`extra_env = { PROWIKI_LOCAL_ACCOUNTS = "true" }`.

## 8. Nätverk

Terraform skapar ett VPC med två publika och två privata subnät i två
tillgänglighetszoner.

- **Databasen** ligger alltid i de privata subnäten, utan publik adress. Bara
  ProWikis säkerhetsgrupp når port 5432, och anslutningen kräver TLS.
- **Load balancern** ligger i de publika subnäten och är det enda som tar emot
  trafik från internet.
- **ProWiki-tasken** behöver nå internet för att hämta imagen och prata med
  Secrets Manager, S3, Entra ID och eventuella AI-tjänster:
  - `nat_gateway = false` (standard): tasken ligger i ett publikt subnät med
    en publik IP-adress, men säkerhetsgruppen släpper bara in trafik från load
    balancern. Billigast.
  - `nat_gateway = true`: tasken ligger i ett privat subnät och går ut via en
    NAT-gateway. Rekommenderas i produktion, kostar runt 350 kr/månad.

## 9. Drift

**Loggar.** ProWikis loggar (JSON) hamnar i CloudWatch, i gruppen
`/ecs/prowiki-prod`. Följ dem med `aws logs tail /ecs/prowiki-prod --follow`.

**Hälsa.** Load balancern kontrollerar `/readyz` (svarar när databasen svarar)
var 15:e sekund och ECS ersätter en task som slutar svara. Med `alert_email`
kommer ett mejl när ingen frisk task finns på 5 minuter. Bekräfta prenumerationen
i mejlet från AWS.

**Backup av databasen.** RDS tar dagliga backuper och sparar transaktionsloggar
för point-in-time-återställning inom `db_backup_retention_days`. Återställ till
en ny instans i konsolen (**Restore to point in time**) och peka om
`prowiki-prod/database-url` i Secrets Manager. När databasen tas bort görs en
sista snapshot, och `db_deletion_protection` hindrar att den tas bort av misstag.

**Backup av bilagor.** S3-bucketen har versionshantering: raderade eller
överskrivna filer går att återställa i 30 dagar. Lägg till AWS Backup eller
replikering till en annan region för längre skydd.

**Uppgradering.** Varje merge till `main` rullar ut en ny version. ProWiki kör
databasmigreringar vid start. För att låsa en version: kör `Deploy to AWS` för
hand med `image_tag`, till exempel `1.4.0`, och radera variabeln `AWS_ROLE_ARN`
så att automatiken stannar.

**Återgå till en tidigare version.** Kör `Deploy to AWS` för hand med en äldre
`sha-<commit>`. Databasmigreringar rullas inte tillbaka.

**Byta databaslösenord.** Öka `db_password_version` och kör `terraform apply`.
Ett nytt lösenord sätts på RDS och i Secrets Manager i samma körning. Starta
sedan om tjänsten (`--force-new-deployment`), eftersom tasken läser
hemligheterna vid start.

**Riva en testmiljö.** Sätt `db_deletion_protection = false`, kör `apply`, och
sedan `terraform destroy -var-file=test.tfvars`. Töm S3-bucketen först.

## 10. Kostnad

Uppskattning per månad i Stockholm (`eu-north-1`), i svenska kronor exklusive
moms, efter AWS listpriser (on-demand) den 8 december 2026, med 1 USD ≈ 10,2 kr.
Priserna ändras, och Savings Plans eller reserverade databasinstanser (1 eller
3 år) sänker kostnaden med 30–60 %. Räkna på din egen konfiguration i
[AWS Pricing Calculator](https://calculator.aws/).

| Del | Liten (10–50 användare) | Mellan (50–300 användare) |
|---|---|---|
| Profil | 0,5 vCPU / 1 GB, db.t4g.micro, 20 GB, utan NAT | 1 vCPU / 2 GB, db.m7g.large, 100 GB, NAT-gateway |
| Fargate (1 task dygnet runt) | ca 200 kr | ca 405 kr |
| Load balancer | ca 195 kr | ca 205 kr |
| Publika IPv4-adresser (3 st) | ca 110 kr | ca 110 kr |
| NAT-gateway | – | ca 350 kr |
| RDS beräkning | ca 120 kr | ca 1 320 kr |
| RDS lagring (gp3) | ca 25 kr | ca 125 kr |
| Secrets Manager, CloudWatch, S3 | ca 20 kr | ca 55 kr |
| **Summa** | **ca 650–750 kr** | **ca 2 500–2 700 kr** |

Så här är siffrorna räknade:

- **Fargate**: 0,0445 USD per vCPU-timme och 0,0049 USD per GB-timme. Till
  skillnad från Azure Container Apps finns ingen gratiskvot eller lägre vilopris,
  så kostnaden är densamma oavsett belastning.
- **Load balancer**: 0,024 USD per timme plus kapacitetsenheter efter trafik.
  En liten wiki använder en bråkdel av en enhet.
- **Publika IPv4-adresser** kostar 0,005 USD per timme styck: två för load
  balancern och en för tasken (eller NAT-gatewayen).
- **NAT-gateway**: 0,046 USD per timme plus 0,046 USD per GB som passerar.
- **RDS**: db.t4g.micro 0,016 USD/timme, db.t4g.small 0,033 USD/timme (ca 240
  kr/månad, ett billigare mellansteg) och db.m7g.large 0,177 USD/timme. gp3-lagring
  0,12 USD per GB och månad. Backup ingår upp till databasens storlek. Multi-AZ
  dubblar både beräkning och lagring.
- **Secrets Manager**: 0,40 USD per hemlighet och månad (3 st). CloudWatch Logs
  0,54 USD per GB som skrivs. S3 0,023 USD per GB.

Den lilla profilen kostar mer i AWS än i Azure (ca 300–600 kr), främst för att
load balancern och de publika IPv4-adresserna kostar en fast summa varje månad,
medan Container Apps har inbyggd HTTPS och en gratiskvot.
