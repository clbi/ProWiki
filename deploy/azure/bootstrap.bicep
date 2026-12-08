// One-time setup for a ProWiki environment in Azure, run by someone with
// Owner (or User Access Administrator + Contributor) on the resource group.
//
// It creates what main.bicep and the GitHub workflow rely on but must not
// create themselves, because it needs role assignments or long-lived secrets:
//   - Key Vault (RBAC mode) that holds every secret
//   - the app's user-assigned managed identity, allowed to read the secrets
//   - the GitHub deploy identity, trusted through OIDC (no client secret),
//     with Contributor on the resource group
//
// See docs/azure.md, step 2.

targetScope = 'resourceGroup'

@description('Azure region. Defaults to the resource group\'s region.')
param location string = resourceGroup().location

@description('Short name used in every resource name, e.g. prowiki.')
@minLength(3)
@maxLength(12)
param namePrefix string = 'prowiki'

@description('Environment name, e.g. prod or test. Part of every resource name.')
@minLength(2)
@maxLength(8)
param environmentName string = 'prod'

@description('GitHub repository allowed to deploy, as owner/name. Case-sensitive.')
param githubRepository string = 'clbi/ProWiki'

@description('GitHub environment the deploy job runs in. The federated credential trusts only that environment.')
param githubEnvironment string = 'azure-${environmentName}'

@description('Object id of a user or group that may manage Key Vault secrets (Key Vault Secrets Officer). Empty to skip.')
param secretsAdminPrincipalId string = ''

@description('Principal type of secretsAdminPrincipalId.')
@allowed(['User', 'Group', 'ServicePrincipal'])
param secretsAdminPrincipalType string = 'User'

@description('Turn on purge protection for the Key Vault. Recommended for production; it cannot be turned off again.')
param keyVaultPurgeProtection bool = true

param tags object = {}

// Keep these names in step with main.bicep.
var suffix = uniqueString(resourceGroup().id)
var baseName = '${namePrefix}-${environmentName}'
var keyVaultName = take('kv${namePrefix}${environmentName}${suffix}', 24)
var appIdentityName = 'id-${baseName}-app'
var deployIdentityName = 'id-${baseName}-github'
var allTags = union({ application: 'prowiki', environment: environmentName }, tags)

// Built-in role definition ids.
var roleContributor = 'b24988ac-6180-42a0-ab88-20f7382dd24c'
var roleKeyVaultSecretsUser = '4633458b-17de-408a-b874-0445c86b69e6'
var roleKeyVaultSecretsOfficer = 'b86a8fe4-44ce-4948-aee5-eccb2c155cd7'

resource keyVault 'Microsoft.KeyVault/vaults@2023-07-01' = {
  name: keyVaultName
  location: location
  tags: allTags
  properties: {
    tenantId: subscription().tenantId
    sku: {
      family: 'A'
      name: 'standard'
    }
    enableRbacAuthorization: true
    // main.bicep reads the database password with getSecret().
    enabledForTemplateDeployment: true
    enableSoftDelete: true
    softDeleteRetentionInDays: 90
    enablePurgeProtection: keyVaultPurgeProtection ? true : null
    publicNetworkAccess: 'Enabled'
  }
}

resource appIdentity 'Microsoft.ManagedIdentity/userAssignedIdentities@2023-01-31' = {
  name: appIdentityName
  location: location
  tags: allTags
}

resource deployIdentity 'Microsoft.ManagedIdentity/userAssignedIdentities@2023-01-31' = {
  name: deployIdentityName
  location: location
  tags: allTags
}

resource githubCredential 'Microsoft.ManagedIdentity/userAssignedIdentities/federatedIdentityCredentials@2023-01-31' = {
  parent: deployIdentity
  name: 'github-${githubEnvironment}'
  properties: {
    issuer: 'https://token.actions.githubusercontent.com'
    subject: 'repo:${githubRepository}:environment:${githubEnvironment}'
    audiences: ['api://AzureADTokenExchange']
  }
}

resource appReadsSecrets 'Microsoft.Authorization/roleAssignments@2022-04-01' = {
  scope: keyVault
  name: guid(keyVault.id, appIdentity.id, roleKeyVaultSecretsUser)
  properties: {
    roleDefinitionId: subscriptionResourceId('Microsoft.Authorization/roleDefinitions', roleKeyVaultSecretsUser)
    principalId: appIdentity.properties.principalId
    principalType: 'ServicePrincipal'
  }
}

resource deployIsContributor 'Microsoft.Authorization/roleAssignments@2022-04-01' = {
  name: guid(resourceGroup().id, deployIdentity.id, roleContributor)
  properties: {
    roleDefinitionId: subscriptionResourceId('Microsoft.Authorization/roleDefinitions', roleContributor)
    principalId: deployIdentity.properties.principalId
    principalType: 'ServicePrincipal'
  }
}

resource adminManagesSecrets 'Microsoft.Authorization/roleAssignments@2022-04-01' = if (!empty(secretsAdminPrincipalId)) {
  scope: keyVault
  name: guid(keyVault.id, secretsAdminPrincipalId, roleKeyVaultSecretsOfficer)
  properties: {
    roleDefinitionId: subscriptionResourceId('Microsoft.Authorization/roleDefinitions', roleKeyVaultSecretsOfficer)
    principalId: secretsAdminPrincipalId
    principalType: secretsAdminPrincipalType
  }
}

output keyVaultName string = keyVault.name
output appIdentityName string = appIdentity.name
@description('Put this in the GitHub variable AZURE_CLIENT_ID.')
output deployClientId string = deployIdentity.properties.clientId
output tenantId string = subscription().tenantId
output subscriptionId string = subscription().subscriptionId
output githubEnvironment string = githubEnvironment
