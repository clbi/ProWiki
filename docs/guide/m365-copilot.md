# Koppla Microsoft 365 Copilot till ProWiki

Den här guiden visar hur Microsoft 365 Copilot (en agent i Copilot Chat eller Teams) och Copilot Studio
kan använda ProWiki via MCP-servern, med inloggning i Microsoft Entra ID och bara för personer i er
egen tenant.

## Så fungerar det

- Copilot loggar in användaren i **Entra**, inte i ProWiki. Entra ger ut en åtkomsttoken för appen
  *ProWiki MCP API*.
- ProWiki godtar bara tokens som är utfärdade för just den appen, i er tenant, och som har scopen
  `MCP.Read` eller `MCP.Write`. Tokens för appar (utan användare) godtas inte.
- Token kopplas till den ProWiki-användare som har loggat in med samma Entra-konto. Personen måste
  alltså ha loggat in i ProWiki med Microsoft minst en gång.
- Copilot ser och gör bara det som användaren själv får göra i ProWiki. Utrymmen som har stängt av AI
  syns inte.
- Ni kan låsa åtkomsten på flera ställen: med tilldelning av grupper och villkorsstyrd åtkomst (MFA,
  hanterad enhet) i Entra, med "My organization only" i Teams utvecklarportal, och med en lista över
  tillåtna klientappar i ProWiki.

Claude, VS Code och andra MCP-klienter fortsätter att logga in via ProWikis egen OAuth som tidigare.

## Förutsättningar

- ProWiki loggar in med Microsoft Entra, med **tenant-id** (ett GUID) ifyllt under
  Inställningar → System → Sign-in. `common` och `organizations` fungerar inte här.
- Du är superadmin i ProWiki och kan registrera appar och ge administratörsmedgivande i Entra.
- Ni har licens för Microsoft 365 Copilot eller Copilot Studio.

I exemplen nedan är ProWiki-adressen `https://prowiki.tootit.se`. Byt ut den mot er egen.

## Steg 1: Registrera appen för ProWikis API i Entra

1. Öppna [Microsoft Entra admin center](https://entra.microsoft.com) → **Identity** → **Applications** →
   **App registrations** → **New registration**.
2. Namn: `ProWiki MCP API`. Kontotyp: **Accounts in this organizational directory only**. Lämna
   redirect URI tom. Välj **Register**.
3. Skriv upp **Application (client) ID**. Det är *API-appens id*.
4. Gå till **Expose an API**. Vid **Application ID URI** väljer du **Add** och behåller förslaget
   `api://<API-appens id>`.
5. Välj **Add a scope** två gånger:

   | Scope name | Who can consent | Admin consent display name |
   |---|---|---|
   | `MCP.Read` | Admins only | Läsa ProWiki via MCP |
   | `MCP.Write` | Admins only | Läsa och ändra i ProWiki via MCP |

6. Rekommenderat: öppna **Manifest** och sätt `requestedAccessTokenVersion` till `2` (under `api`).
   ProWiki godtar både version 1 och 2, men version 2 är Microsofts rekommendation.
7. Bara vissa personer ska kunna använda kopplingen? Gå till **Enterprise applications** → *ProWiki MCP
   API* → **Properties** och sätt **Assignment required?** till **Yes**. Lägg sedan till grupperna under
   **Users and groups**.

## Steg 2: Registrera klientappen för Copilot

Copilot behöver en egen app med en hemlighet för att kunna be Entra om tokens för ProWiki.

1. **App registrations** → **New registration**. Namn: `ProWiki Copilot-koppling`. Kontotyp:
   **Accounts in this organizational directory only**.
2. Redirect URI: välj **Web** och ange
   `https://teams.microsoft.com/api/platform/v1.0/oAuthRedirect`. Välj **Register**.
3. Skriv upp **Application (client) ID**. Det är *klientappens id*.
4. **Certificates & secrets** → **New client secret**. Kopiera värdet direkt, det visas bara en gång.
5. **API permissions** → **Add a permission** → **My APIs** → *ProWiki MCP API* → **Delegated
   permissions** → kryssa i `MCP.Read` och `MCP.Write` → **Add permissions**.
6. Välj **Grant admin consent for <er organisation>**.

## Steg 3: Slå på Entra-tokens i ProWiki

1. Gå till **Inställningar** → **AI** → avsnittet **MCP server** → **Microsoft 365 Copilot and other
   Entra apps**.
2. Kryssa i **Accept Entra access tokens**.
3. **Identity provider (tenant)**: välj er Microsoft-inloggning.
4. **ProWiki API app, application (client) id**: klistra in *API-appens id* från steg 1.
5. **Allowed client apps**: klistra in *klientappens id* från steg 2. Då godtas bara tokens som Copilot-
   kopplingen har begärt. Lämnar du fältet tomt godtas alla appar som API-appen har gett sina scopes.
6. Välj **Save**.

Kontrollera också att **MCP server on** är ikryssad. Om Copilot ska kunna ändra data ska **Allow tools
that change data** vara ikryssad.

## Steg 4: Registrera OAuth-klienten i Teams utvecklarportal

1. Öppna [Teams Developer Portal](https://dev.teams.microsoft.com/tools) → **Tools** → **OAuth client
   registration** → **Register client** (eller **New OAuth client registration**).
2. Fyll i:

   | Fält | Värde |
   |---|---|
   | Registration name | `ProWiki` |
   | Base URL | `https://prowiki.tootit.se/mcp` |
   | Restrict usage by org | **My organization only** |
   | Restrict usage by app | **Any Teams app** (krävs för MCP, annars svarar varje anrop 404) |
   | Client ID | *klientappens id* från steg 2 |
   | Client secret | hemligheten från steg 2 |
   | Authorization endpoint | `https://login.microsoftonline.com/<tenant-id>/oauth2/v2.0/authorize` |
   | Token endpoint | `https://login.microsoftonline.com/<tenant-id>/oauth2/v2.0/token` |
   | Refresh endpoint | `https://login.microsoftonline.com/<tenant-id>/oauth2/v2.0/token` |
   | Scope | `api://<API-appens id>/MCP.Write offline_access` |
   | Enable PKCE | På |

   Vill du bara ge läsrätt använder du `MCP.Read` i stället för `MCP.Write`.
3. Välj **Save** och kopiera **OAuth client registration ID**.

## Steg 5: Skapa agenten

Bygg en deklarativ agent med ett MCP-plugin, till exempel med **Microsoft 365 Agents Toolkit** i VS Code:

1. Skapa en ny agent och lägg till en åtgärd från en MCP-server med adressen
   `https://prowiki.tootit.se/mcp`.
2. Sätt autentiseringen i pluginmanifestet till registreringen från steg 4:

   ```json
   "auth": {
     "type": "OAuthPluginVault",
     "reference_id": "<OAuth client registration ID>"
   }
   ```

3. Publicera agenten till organisationen och godkänn den i Teams admin center.

Första gången någon använder agenten får hen logga in med sitt Microsoft-konto. Sedan kan agenten söka
i sidor, läsa och skapa ärenden, med mera, med personens egna behörigheter.

Microsofts egna instruktioner för agenten finns i
[Build plugins from an MCP server](https://learn.microsoft.com/microsoft-365/copilot/extensibility/build-mcp-plugins) och
[Configure OAuth 2.0 authentication](https://learn.microsoft.com/microsoft-365/copilot/extensibility/plugin-authentication-oauth).

## Alternativ: Copilot Studio

1. I agenten: **Tools** → **Add a tool** → **Model Context Protocol**. Server-URL:
   `https://prowiki.tootit.se/mcp`.
2. Autentisering: **OAuth 2.0** → **Manual**, med samma klient-id, hemlighet, adresser och scope som i
   steg 4.
3. När verktyget är skapat visar Copilot Studio en **Redirect URL**. Lägg till den som en **Web**-
   redirect-URI på klientappen från steg 2.

## Felsökning

ProWiki loggar varje nekad Entra-token i **Inställningar** → **Säkerhet**, som "Entra access token
refused on the MCP server", med orsaken i detaljerna:

| Orsak | Åtgärd |
|---|---|
| the user has never signed in to ProWiki | Personen loggar in i ProWiki med Microsoft en gång |
| the token is for another application | Scopen i steg 4 ska börja med `api://<API-appens id>/` |
| lacks the MCP.Read or MCP.Write scope | Kontrollera scopen och att admin consent är gett i steg 2 |
| client app ... is not allowed | Lägg till klientappens id i ProWiki, steg 3 |
| issuer ... is not the configured tenant | Tenant-id i ProWikis Microsoft-inloggning och i adresserna i steg 4 måste vara samma |

## Säkerhet

- Lägg gärna en policy för villkorsstyrd åtkomst på *ProWiki MCP API*, till exempel med krav på MFA
  eller hanterad enhet.
- Hemligheten i steg 2 har ett utgångsdatum. Lägg in en påminnelse om att byta den, både i Entra och i
  Teams utvecklarportal.
- Stänger du av **Accept Entra access tokens** i ProWiki slutar alla Copilot-anrop fungera direkt.
