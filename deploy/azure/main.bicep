// ProWiki on Azure: Container Apps + PostgreSQL Flexible Server.
//
// Run bootstrap.bicep once first; it creates the Key Vault and identities this
// template uses. Then put these secrets in the Key Vault (docs/azure.md):
//   prowiki-secret-key        PROWIKI_SECRET_KEY (never change it later)
//   postgres-admin-password   database administrator password
//   oidc-entra-client-secret  only when entraTenantId/entraClientId are set
//
// The GitHub workflow .github/workflows/azure-deploy.yml deploys this on every
// new image from main. Step-by-step guide: docs/azure.md.

targetScope = 'resourceGroup'

// ---- Naming --------------------------------------------------------------

@description('Azure region. Defaults to the resource group\'s region.')
param location string = resourceGroup().location

@description('Short name used in every resource name. Must match bootstrap.bicep.')
@minLength(3)
@maxLength(12)
param namePrefix string = 'prowiki'

@description('Environment name, e.g. prod or test. Must match bootstrap.bicep.')
@minLength(2)
@maxLength(8)
param environmentName string = 'prod'

param tags object = {}

// ---- Application ---------------------------------------------------------

@description('Container image without tag.')
param image string = 'ghcr.io/clbi/prowiki'

@description('Image tag. The deploy workflow passes sha-<commit> so every deploy is a new, traceable revision.')
param imageTag string = 'main'

@description('vCPU per replica, as a string: 0.25, 0.5, 0.75, 1, 1.25, 1.5, 1.75 or 2.')
param cpu string = '0.5'

@description('Memory per replica; must be 2 GiB per vCPU, e.g. 1Gi for 0.5 vCPU.')
param memory string = '1Gi'

@description('Keep at least one replica so background jobs (recurrences, digests, sync) keep running.')
@minValue(0)
param minReplicas int = 1

@description('Real-time co-editing keeps rooms in one process, so more than 1 replica splits editors of the same page. Raise only if you accept that.')
@minValue(1)
param maxReplicas int = 1

@description('Email of the first superadmin (PROWIKI_BOOTSTRAP_ADMIN_EMAIL). With local accounts the one-time password link is in the container logs.')
param bootstrapAdminEmail string = ''

@description('Extra plain environment variables: [{ name: \'PROWIKI_DIGEST_HOUR\', value: \'7\' }].')
param extraEnv array = []

@description('Extra environment variables read from Key Vault: [{ name: \'PROWIKI_SMTP_PASSWORD\', secretName: \'smtp-password\' }]. The secret must exist before deploying.')
param extraSecretEnv array = []

// ---- Sign-in -------------------------------------------------------------

@description('Entra ID tenant id for OIDC sign-in. Leave empty to configure sign-in in the app instead (System settings > Sign-in).')
param entraTenantId string = ''

@description('Entra ID application (client) id. The client secret is read from Key Vault secret oidc-entra-client-secret.')
param entraClientId string = ''

// ---- Attachments ---------------------------------------------------------

@description('Mount an Azure Files share at /data/attachments (PROWIKI_STORAGE_DIR) for attachments.')
param attachmentsOnAzureFiles bool = true

@description('Size limit of the attachments share in GiB; you pay for what is used.')
param attachmentShareQuotaGB int = 100

@description('Sets PROWIKI_ATTACHMENT_STORAGE. Empty leaves the choice to a superadmin under System settings > Attachment storage.')
@allowed(['', 'db', 'local', 'sharepoint'])
param attachmentStorage string = 'local'

// ---- Database ------------------------------------------------------------

@allowed(['15', '16', '17'])
param postgresVersion string = '16'

@description('Compute size, e.g. Standard_B1ms, Standard_B2s (Burstable) or Standard_D2ds_v5 (General Purpose).')
param postgresSkuName string = 'Standard_B1ms'

@allowed(['Burstable', 'GeneralPurpose', 'MemoryOptimized'])
param postgresSkuTier string = 'Burstable'

@minValue(32)
param postgresStorageGB int = 32

@minValue(7)
@maxValue(35)
param postgresBackupRetentionDays int = 7

@description('Copy backups to the paired region. Can only be set when the server is created.')
param postgresGeoRedundantBackup bool = false

@description('Zone-redundant standby server (not available on Burstable). Doubles the compute cost.')
param postgresHighAvailability bool = false

param postgresAdministratorLogin string = 'prowikiadmin'

// ---- Network -------------------------------------------------------------

@description('Put Container Apps and PostgreSQL in a VNet: the database gets no public endpoint and the storage account accepts the app subnet only. Can only be chosen when the environment is created.')
param privateNetworking bool = false

@description('Address space for the VNet (at least /22).')
param vnetAddressPrefix string = '10.40.0.0/22'

@description('Spread the Container Apps environment across availability zones (needs privateNetworking).')
param zoneRedundant bool = false

// ---- Domain --------------------------------------------------------------

@description('Custom host name, e.g. wiki.example.com. Create the DNS records first (docs/azure.md, step 7).')
param customDomainName string = ''

@description('Set to true on the second deploy, once the managed certificate for customDomainName exists.')
param customDomainCertificateBound bool = false

// ---- Monitoring ----------------------------------------------------------

@minValue(30)
param logRetentionDays int = 30

@description('Run a standard availability test on /readyz every 5 minutes from two locations (billed per run).')
param availabilityTest bool = false

@description('Email that gets availability alerts. Empty for no alerts.')
param alertEmail string = ''

// ---- Resources -----------------------------------------------------------

// Keep these names in step with bootstrap.bicep.
var suffix = uniqueString(resourceGroup().id)
var baseName = '${namePrefix}-${environmentName}'
var keyVaultName = take('kv${namePrefix}${environmentName}${suffix}', 24)
var appIdentityName = 'id-${baseName}-app'
var allTags = union({ application: 'prowiki', environment: environmentName }, tags)

resource keyVault 'Microsoft.KeyVault/vaults@2023-07-01' existing = {
  name: keyVaultName
}

module network 'modules/network.bicep' = if (privateNetworking) {
  name: 'network'
  params: {
    location: location
    baseName: baseName
    addressPrefix: vnetAddressPrefix
    tags: allTags
  }
}

module monitoring 'modules/monitoring.bicep' = {
  name: 'monitoring'
  params: {
    location: location
    baseName: baseName
    tags: allTags
    retentionDays: logRetentionDays
  }
}

module postgres 'modules/postgres.bicep' = {
  name: 'postgres'
  params: {
    location: location
    baseName: baseName
    tags: allTags
    version: postgresVersion
    skuName: postgresSkuName
    skuTier: postgresSkuTier
    storageSizeGB: postgresStorageGB
    backupRetentionDays: postgresBackupRetentionDays
    geoRedundantBackup: postgresGeoRedundantBackup
    highAvailability: postgresHighAvailability
    administratorLogin: postgresAdministratorLogin
    administratorPassword: keyVault.getSecret('postgres-admin-password')
    delegatedSubnetId: privateNetworking ? network!.outputs.postgresSubnetId : ''
    privateDnsZoneId: privateNetworking ? network!.outputs.postgresDnsZoneId : ''
    keyVaultName: keyVaultName
  }
}

module storage 'modules/storage.bicep' = if (attachmentsOnAzureFiles) {
  name: 'storage'
  params: {
    location: location
    baseName: baseName
    tags: allTags
    shareQuotaGB: attachmentShareQuotaGB
    appsSubnetId: privateNetworking ? network!.outputs.appsSubnetId : ''
  }
}

module app 'modules/app.bicep' = {
  name: 'app'
  params: {
    location: location
    baseName: baseName
    tags: allTags
    workspaceName: monitoring.outputs.workspaceName
    appsSubnetId: privateNetworking ? network!.outputs.appsSubnetId : ''
    zoneRedundant: privateNetworking && zoneRedundant
    appIdentityName: appIdentityName
    keyVaultName: keyVaultName
    databaseUrlSecretUri: postgres.outputs.databaseUrlSecretUri
    image: '${image}:${imageTag}'
    cpu: cpu
    memory: memory
    minReplicas: minReplicas
    maxReplicas: maxReplicas
    bootstrapAdminEmail: bootstrapAdminEmail
    attachmentStorage: attachmentsOnAzureFiles || attachmentStorage != 'local' ? attachmentStorage : ''
    storageAccountName: attachmentsOnAzureFiles ? storage!.outputs.accountName : ''
    storageShareName: attachmentsOnAzureFiles ? storage!.outputs.shareName : ''
    entraTenantId: entraTenantId
    entraClientId: entraClientId
    customDomainName: customDomainName
    customDomainCertificateBound: customDomainCertificateBound
    extraEnv: extraEnv
    extraSecretEnv: extraSecretEnv
  }
}

module availability 'modules/availability.bicep' = if (availabilityTest) {
  name: 'availability'
  params: {
    location: location
    baseName: baseName
    tags: allTags
    appInsightsName: monitoring.outputs.appInsightsName
    readyUrl: '${app.outputs.url}/readyz'
    alertEmail: alertEmail
  }
}

output url string = app.outputs.url
output defaultFqdn string = app.outputs.defaultFqdn
output containerAppName string = app.outputs.appName
output customDomainVerificationId string = app.outputs.customDomainVerificationId
output postgresFqdn string = postgres.outputs.fqdn
output keyVaultName string = keyVaultName
