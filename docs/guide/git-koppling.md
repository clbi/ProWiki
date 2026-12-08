# Flytta ärenden automatiskt från Git

Den här guiden visar steg för steg hur du kopplar ett utrymme i ProWiki till Git, så att ärenden flyttar sig i
arbetsflödet när utvecklarna jobbar i GitLab, GitHub eller Azure DevOps. Exemplen kommer från demoutrymmet
Payments (nyckel `PAY`) med arbetsflödet *Backlog → Selected → In progress → In review → Done*.

Du behöver vara **admin i utrymmet** för att göra inställningarna. Alla inställningar finns under
**Utrymmet › Settings** (kugghjulet i utrymmets meny).

## Välj sätt

ProWiki har tre sätt att flytta ärenden utifrån Git. De går att kombinera.

| Sätt | Vad flyttar ärendet | Fungerar med | Kräver |
|---|---|---|---|
| [A. GitLab-webhook + automationsregler](#a-gitlab-webhook-och-automationsregler) | Branch skapas, merge request öppnas, mergas eller stängs, pipeline lyckas eller fallerar. Du väljer själv vilken status varje händelse ger. | GitLab (gitlab.com och egen server) | GitLab måste nå ProWiki över nätet |
| [B. Ärendesynk](#b-ärendesynk-med-gitlab-github-och-azure-devops) | Issuet stängs eller öppnas igen. Stängt issue ger klar-status, återöppnat ger pågående. | GitLab, GitHub, Azure DevOps | En åtkomsttoken. ProWiki behöver ingen publik adress |
| [C. Inkommande webhook + automationsregler](#c-github-och-azure-devops-pull-requests-via-inkommande-webhook) | Valfri händelse som Git-tjänsten skickar, till exempel att en pull request öppnas eller stängs. | GitHub, Azure DevOps och andra | Git-tjänsten måste nå ProWiki över nätet |

**Tumregel:** Arbetar ni i GitLab, börja med A. Vill ni att produktägare skapar stories i ProWiki som blir issues
hos utvecklarna, lägg till B. Använder ni GitHub eller Azure DevOps och vill följa pull requests, använd C.

Ärendet hittas med hjälp av **ärendenyckeln**, till exempel `PAY-10`. Skriv nyckeln i branchnamnet, i titeln eller
beskrivningen på merge requesten (eller pull requesten), eller i commit-meddelandet.

---

## A. GitLab-webhook och automationsregler

### Steg 1: Skapa GitLab-kopplingen i ProWiki

1. Öppna utrymmet och gå till **Settings › GitLab**.
2. Under **Connect GitLab**, fyll i ett namn (till exempel `Webshop`) och adressen till GitLab-projektet eller
   gruppen, till exempel `https://gitlab.example.com/webshop/payments`. Adressen används bara som länk.
3. Klicka **Connect**.

![Formuläret Connect GitLab ifyllt](../images/guide/git/01-gitlab-anslut.png)

ProWiki visar nu en **URL** och en **Secret token** i en gul ruta. Kopiera båda med **Copy**.
**Den hemliga token visas bara den här gången.** Tappar du bort den, koppla bort och skapa kopplingen igen.

![Webhook-URL och hemlig token som visas en gång](../images/guide/git/02-gitlab-webhook-hemlighet.png)

> Webhook-adressen bygger på serverns publika adress (`PROWIKI_BASE_URL`). GitLab måste kunna nå den adressen.
> Står det `localhost` eller en intern adress som GitLab inte når, rätta `PROWIKI_BASE_URL` först.

### Steg 2: Lägg till webhooken i GitLab

1. Öppna projektet i GitLab och gå till **Settings › Webhooks** och klicka **Add new webhook**.
   (Vill du koppla en hel grupp görs det under gruppens **Settings › Webhooks**. Grupp-webhooks kräver GitLab
   Premium.)
2. **URL:** klistra in URL:en från ProWiki.
3. **Secret token:** klistra in den hemliga token från ProWiki. GitLab skickar den i huvudet `X-Gitlab-Token`.
4. Under **Trigger**, kryssa i:
   - **Push events** (branchar och commits)
   - **Merge request events**
   - **Pipeline events** (behövs bara om du vill ha regler för pipelines)
5. Låt **Enable SSL verification** vara påslaget och klicka **Add webhook**.
6. Testa: välj **Test › Push events** på webhooken. GitLab ska svara `HTTP 202`. Leveransen syns sedan i ProWiki
   (se [steg 5](#steg-5-kontrollera-leveranserna)), oftast som *ignored* eftersom testet saknar ärendenyckel.
   Det är helt i sin ordning.

### Steg 3: Skapa automationsregler som flyttar ärendet

Kopplingen länkar branchar, merge requests och commits till ärendet. Det är automationsreglerna som flyttar det.

1. Gå till **Settings › Automation** och klicka **New rule**.
2. Ge regeln ett namn, till exempel *Klar när merge requesten mergas*.
3. Under **When**, välj **GitLab: a merge request is merged**.
4. Under **Then**, välj **Move to status** och statusen **Done**.
5. Klicka **Create rule**.

![Ny regel: när en merge request mergas, flytta till Done](../images/guide/git/03-regel-merge-klar.png)

Gör likadant för de andra stegen i flödet. En vanlig uppsättning:

| Regel | When | If the item matches | Then |
|---|---|---|---|
| Påbörja när en branch skapas | GitLab: a branch is created | `category = todo` | Move to status *In progress* |
| Till granskning när en merge request öppnas | GitLab: a merge request is opened | | Move to status *In review*, och Add comment `Merge request öppnad: {{url}}` |
| Klar när merge requesten mergas | GitLab: a merge request is merged | | Move to status *Done* |
| Kommentera när pipelinen fallerar | GitLab: a pipeline fails | | Add comment `Pipelinen på {{ref}} fallerade: {{url}}` |

![De fyra GitLab-reglerna i listan](../images/guide/git/04-regler.png)

Tips:

- **If the item matches** använder samma frågespråk som ärendelistan. `category = todo` gör att en ny branch bara
  flyttar ärenden som inte redan är påbörjade, så att ett ärende i *In review* inte hoppar tillbaka.
  Du kan också begränsa till en typ, till exempel `type = story`.
- *A merge request is opened* körs även när en stängd merge request öppnas igen.
- Statusnamnet måste finnas i ärendetypens arbetsflöde. Reglerna körs med admin-rättigheter, men obligatoriska
  fält i arbetsflödet gäller fortfarande.
- I kommentarer kan du använda `{{url}}`, `{{title}}`, `{{ref}}`, `{{branch}}`, `{{project}}` och `{{user}}`
  från GitLab-händelsen.

### Steg 4: Arbeta som vanligt i GitLab

Utvecklarna behöver bara få med ärendenyckeln:

- Branch: `PAY-10-network-tokens`
- Merge request: `PAY-10: Save card with network tokens`
- Commit: `PAY-10 Store cards as network tokens`

Så här flyttar sig ärendet `PAY-10`:

1. Branchen pushas → ärendet går från *Backlog* till *In progress*.
2. Merge requesten öppnas → *In review*. Under **Development** syns merge request, branch, pipeline och commits.

![Ärendet i In review med merge request, branch, pipeline och commit under Development](../images/guide/git/05-arende-granskning.png)

3. Merge requesten mergas → *Done*.

![Ärendet i Done efter merge](../images/guide/git/08-arende-klar.png)

Under fliken **History** på ärendet syns varje statusbyte som ProWiki gjort.

![Historiken visar Backlog → In progress → In review → Done](../images/guide/git/09-arende-historik.png)

### Steg 5: Kontrollera leveranserna

Gå till **Settings › GitLab**. Under **Recent deliveries** syns allt GitLab har skickat och vad ProWiki gjorde:

- **processed**: ProWiki hittade ärendet, till exempel `PAY-10: mr.merged`.
- **ignored**: inget att göra, till exempel `no PAY keys in merge request !58` (nyckeln saknas) eller
  `event issue is not used` (fel händelsetyp ikryssad i GitLab).
- **failed**: något gick fel. Felet står i raden.

Med knappen till höger (**Replay**) körs en leverans igen, till exempel efter att du lagt till en regel som
saknades.

![Recent deliveries med processade push-, merge request- och pipeline-händelser](../images/guide/git/06-gitlab-leveranser.png)

Under **Settings › Automation › Recent runs** syns varje regel som körts, på vilket ärende, och om den blev
*done*, *skipped* (villkoret matchade inte) eller *failed*.

![Recent runs visar att reglerna körts på PAY-10](../images/guide/git/07-regelkorningar.png)

---

## B. Ärendesynk med GitLab, GitHub och Azure DevOps

Med ärendesynk skapar ProWiki ett issue (eller work item i Azure DevOps) för ärendet och håller titel,
beskrivning och etiketter uppdaterade. När utvecklarna **stänger issuet** flyttas ärendet till klar, och när
issuet **öppnas igen** flyttas ärendet tillbaka till pågående. ProWiki kollar issuen var **andra minut**, så
servern behöver ingen publik adress.

Ärendesynk följer bara öppet/stängt. Vill du ha fler steg, som *In review*, kombinera med A eller C.

### Steg 1: Skapa en åtkomsttoken i Git-tjänsten

| Tjänst | Token |
|---|---|
| GitLab | Projekt- eller personlig åtkomsttoken med scope **api** |
| GitHub | Fine-grained token för repot med **Issues: Read and write** |
| Azure DevOps | Personal access token med **Work Items: Read & write** |

Servern måste ha `PROWIKI_SECRET_KEY` satt, annars kan ProWiki inte spara token (den lagras krypterad). Saknas
den visar fliken en gul varning.

### Steg 2: Koppla projektet i ProWiki

1. Gå till **Settings › Issue sync** och klicka **Connect a project**.
2. Välj **Tracker**: GitLab, GitHub eller Azure DevOps.
3. Fyll i:
   - **Server**: `https://gitlab.com` eller er egen GitLab-server. För GitHub `https://api.github.com`
     (GitHub Enterprise Server: `https://github.example.com/api/v3`).
   - **Project**: `grupp/projekt` i GitLab, **Repository** `ägare/repo` i GitHub.
   - **Access token**: token från steg 1.
4. Under **Send new items automatically**, kryssa i de ärendetyper som ska bli issues direkt när de skapas,
   till exempel **Story**. Andra ärenden skickas för hand från ärendesidan.
5. Klicka **Connect**. ProWiki provar token mot tjänsten innan kopplingen sparas.

![Issue sync-formuläret för GitLab](../images/guide/git/10-arendesynk-gitlab.png)

För **Azure DevOps** anger du **Organization URL** (`https://dev.azure.com/din-organisation`), projektets namn
och **Work item type** (standard *User Story*). ProWiki hittar själv work item-typens klar- och aktiva tillstånd.

![Issue sync-formuläret för Azure DevOps](../images/guide/git/12-arendesynk-azure.png)

Kopplingen syns sedan i listan. En grön prick betyder att synken fungerar, en röd att senaste kontrollen
misslyckades (felet står under).

![Den sparade kopplingen i listan](../images/guide/git/11-arendesynk-ansluten.png)

### Steg 3: Skapa issuet från ärendet

Ärenden av de typer du kryssade i får ett issue automatiskt. För andra ärenden: öppna ärendet och klicka
**Create issue in GitLab** (eller GitHub, Azure DevOps) i högerspalten. Länken till issuet och dess läge
(*open* eller *closed*) visas sedan där.

![Ärendet med länk till GitLab-issue #42](../images/guide/git/13-arende-med-issue.png)

### Steg 4: Stäng issuet i Git

När utvecklaren stänger issuet flyttar ProWiki ärendet till den första statusen i arbetsflödet som räknas som
klar (här *Done*) inom ett par minuter. Öppnas issuet igen flyttas ärendet till den första pågående statusen.

![Ärendet i Done efter att GitLab-issuet stängts](../images/guide/git/14-arende-issue-stangd.png)

Det fungerar åt andra hållet också: flyttar du ärendet till klar i ProWiki stängs issuet. Titel, beskrivning och
etiketter ska redigeras i ProWiki, eftersom ändringar i issuet skrivs över. **Stop syncing** (ikonen bredvid
issuet) slutar synka men behåller issuet.

---

## C. GitHub och Azure DevOps pull requests via inkommande webhook

För GitHub och Azure DevOps finns ingen färdig koppling för pull requests, men en **inkommande webhook** kan ta
emot deras händelser och köra automationsregler, precis som GitLab-händelserna i A.

### Steg 1: Skapa den inkommande webhooken i ProWiki

1. Gå till **Settings › Webhooks** och klicka **New incoming webhook**.
2. Fyll i:

   | Fält | GitHub | Azure DevOps |
   |---|---|---|
   | Name | `GitHub pull requests` | `Azure DevOps pull requests` |
   | Item key path | `pull_request.title` | `resource.title` |
   | Event path | `action` | `resource.status` |

   **Item key path** pekar ut var i JSON-datat ärendenyckeln står, här pull requestens titel. **Event path**
   pekar ut händelsens namn, som reglerna sedan kan välja på.
3. Spara. Kopiera **URL** och **hemlig token**, som visas en gång.

![Ny inkommande webhook för GitHub pull requests](../images/guide/git/15-webhook-github.png)

### Steg 2: Lägg till webhooken i Git-tjänsten

**GitHub:** Repo › **Settings › Webhooks › Add webhook**.

- **Payload URL**: URL:en från ProWiki med token på slutet: `https://prowiki.example.com/hooks/in/<id>?token=<hemlig token>`.
  GitHub kan inte skicka egna huvuden, därför ligger token i adressen.
- **Content type**: `application/json` (viktigt, standardvalet fungerar inte).
- **Secret**: kan lämnas tomt.
- **Which events**: *Let me select individual events* och kryssa i **Pull requests**.

**Azure DevOps:** Project settings › **Service hooks** › **+** › **Web Hooks**.

- Trigger: **Pull request created** för att flytta till granskning, och en till service hook med
  **Pull request updated** för att fånga när den slutförs.
- **URL**: URL:en från ProWiki.
- **HTTP headers**: `X-ProWiki-Token: <hemlig token>`.

### Steg 3: Skapa reglerna

Gå till **Settings › Automation › New rule**, välj **When: Webhook: a call matches an item**, välj webhooken
under **From webhook** och skriv händelsen under **Event**:

| Regel | Event (GitHub) | Event (Azure DevOps) | Then |
|---|---|---|---|
| Till granskning när en PR öppnas | `opened` | `active` | Move to status *In review* |
| Klar när en PR stängs | `closed` | `completed` | Move to status *Done* |

![Regel som flyttar till Done när en GitHub-PR stängs](../images/guide/git/16-regel-github.png)

Observera att GitHub skickar `closed` både när en pull request mergas och när den stängs utan merge. I Azure DevOps
betyder `completed` slutförd och `abandoned` övergiven.

### Steg 4: Kontrollera leveranserna

Öppna webhooken under **Settings › Webhooks**. Under **Recent deliveries** syns varje anrop, dess händelse och
resultat, till exempel `PAY-17: matched`. Även här kan du köra om en leverans.

![Leveranserna från GitHub: opened och closed matchade PAY-17](../images/guide/git/17-webhook-leveranser.png)

---

## Felsökning

| Problem | Orsak och åtgärd |
|---|---|
| GitLab visar `401` när webhooken testas | Fel hemlig token. Skapa kopplingen igen i ProWiki och klistra in den nya token i GitLab. |
| Inget syns under Recent deliveries | GitLab eller GitHub når inte ProWiki. Kontrollera `PROWIKI_BASE_URL`, brandvägg och att adressen är https. Se webhookens egen logg i Git-tjänsten. |
| Leveransen är *ignored* med `no PAY keys…` | Ärendenyckeln saknas i branchnamnet, merge requesten eller commit-meddelandet, eller så tillhör nyckeln ett annat utrymme. |
| Leveransen är *processed* men ärendet flyttar sig inte | Det saknas en regel för händelsen, eller så matchade inte villkoret. Titta under **Recent runs**. Lägg till regeln och klicka **Replay** på leveransen. |
| Regelkörningen är *failed* | Statusen finns inte i ärendetypens arbetsflöde, eller ett obligatoriskt fält saknas. Felet står i raden. |
| Ärendesynken har röd prick | Token har gått ut eller saknar rättigheter. Öppna kopplingen, klistra in en ny token och spara. |
| Issuet är stängt men ärendet står kvar | Vänta upp till två minuter. Arbetsflödet måste ha en status i kategorin *done*. |
