// Parameters for the production environment. Copy this file for more
// environments (test.bicepparam with environmentName = 'test', and so on).
// Every parameter and its default is described in main.bicep.
using 'main.bicep'

param namePrefix = 'prowiki'
param environmentName = 'prod'

// The deploy workflow sets PROWIKI_IMAGE_TAG to sha-<commit>.
param imageTag = readEnvironmentVariable('PROWIKI_IMAGE_TAG', 'main')

param bootstrapAdminEmail = 'admin@example.com'

// Small profile (about 10-50 users). For the medium profile in docs/azure.md:
//   cpu = '1', memory = '2Gi'
//   postgresSkuName = 'Standard_D2ds_v5', postgresSkuTier = 'GeneralPurpose'
//   postgresStorageGB = 128, postgresBackupRetentionDays = 14
//   privateNetworking = true, availabilityTest = true
param cpu = '0.5'
param memory = '1Gi'
param postgresSkuName = 'Standard_B1ms'
param postgresSkuTier = 'Burstable'
param postgresStorageGB = 32

param privateNetworking = false

// Entra ID sign-in; or leave empty and set it up in the app.
param entraTenantId = ''
param entraClientId = ''

// Custom domain: see docs/azure.md, step 7.
param customDomainName = ''
param customDomainCertificateBound = false

param availabilityTest = false
param alertEmail = ''
