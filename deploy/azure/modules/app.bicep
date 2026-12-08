// Container Apps environment and the ProWiki container app.

param location string
param baseName string
param tags object

param workspaceName string
param appsSubnetId string = ''
param zoneRedundant bool

param appIdentityName string
param keyVaultName string
param databaseUrlSecretUri string

param image string
param cpu string
param memory string
param minReplicas int
param maxReplicas int

param bootstrapAdminEmail string
param attachmentStorage string
param storageAccountName string = ''
param storageShareName string = ''

param entraTenantId string
param entraClientId string

param customDomainName string
param customDomainCertificateBound bool

param extraEnv array
param extraSecretEnv array

var appName = 'ca-${baseName}'
var mountAttachments = !empty(storageAccountName)
var attachmentDir = '/data/attachments'

resource workspace 'Microsoft.OperationalInsights/workspaces@2023-09-01' existing = {
  name: workspaceName
}

resource appIdentity 'Microsoft.ManagedIdentity/userAssignedIdentities@2023-01-31' existing = {
  name: appIdentityName
}

resource keyVault 'Microsoft.KeyVault/vaults@2023-07-01' existing = {
  name: keyVaultName
}

resource storageAccount 'Microsoft.Storage/storageAccounts@2023-05-01' existing = if (mountAttachments) {
  name: mountAttachments ? storageAccountName : 'unused'
}

resource environment 'Microsoft.App/managedEnvironments@2024-03-01' = {
  name: 'cae-${baseName}'
  location: location
  tags: tags
  properties: {
    appLogsConfiguration: {
      destination: 'log-analytics'
      logAnalyticsConfiguration: {
        customerId: workspace.properties.customerId
        sharedKey: workspace.listKeys().primarySharedKey
      }
    }
    workloadProfiles: [
      {
        name: 'Consumption'
        workloadProfileType: 'Consumption'
      }
    ]
    vnetConfiguration: empty(appsSubnetId)
      ? null
      : {
          infrastructureSubnetId: appsSubnetId
          internal: false
        }
    zoneRedundant: zoneRedundant
  }
}

resource attachmentsStorage 'Microsoft.App/managedEnvironments/storages@2024-03-01' = if (mountAttachments) {
  parent: environment
  name: 'attachments'
  properties: {
    azureFile: {
      accountName: storageAccountName
      accountKey: storageAccount!.listKeys().keys[0].value
      shareName: storageShareName
      accessMode: 'ReadWrite'
    }
  }
}

var defaultFqdn = '${appName}.${environment.properties.defaultDomain}'
var publicHost = empty(customDomainName) ? defaultFqdn : customDomainName
// Built from its name, not the resource, so the app does not depend on the
// certificate (the certificate depends on the app).
var certificateName = 'cert-${replace(customDomainName, '.', '-')}'
var certificateId = resourceId('Microsoft.App/managedEnvironments/managedCertificates', environment.name, certificateName)

var useEntra = !empty(entraTenantId) && !empty(entraClientId)

var secrets = concat(
  [
    {
      name: 'database-url'
      keyVaultUrl: databaseUrlSecretUri
      identity: appIdentity.id
    }
    {
      name: 'prowiki-secret-key'
      keyVaultUrl: '${keyVault.properties.vaultUri}secrets/prowiki-secret-key'
      identity: appIdentity.id
    }
  ],
  useEntra
    ? [
        {
          name: 'oidc-entra-client-secret'
          keyVaultUrl: '${keyVault.properties.vaultUri}secrets/oidc-entra-client-secret'
          identity: appIdentity.id
        }
      ]
    : [],
  map(extraSecretEnv, s => {
    name: s.secretName
    keyVaultUrl: '${keyVault.properties.vaultUri}secrets/${s.secretName}'
    identity: appIdentity.id
  })
)

var env = concat(
  [
    { name: 'PROWIKI_DATABASE_URL', secretRef: 'database-url' }
    { name: 'PROWIKI_SECRET_KEY', secretRef: 'prowiki-secret-key' }
    { name: 'PROWIKI_BASE_URL', value: 'https://${publicHost}' }
    { name: 'PROWIKI_HTTP_ADDR', value: ':8080' }
    { name: 'PROWIKI_LOG_FORMAT', value: 'json' }
  ],
  empty(bootstrapAdminEmail) ? [] : [{ name: 'PROWIKI_BOOTSTRAP_ADMIN_EMAIL', value: bootstrapAdminEmail }],
  mountAttachments ? [{ name: 'PROWIKI_STORAGE_DIR', value: attachmentDir }] : [],
  empty(attachmentStorage) ? [] : [{ name: 'PROWIKI_ATTACHMENT_STORAGE', value: attachmentStorage }],
  useEntra
    ? [
        { name: 'PROWIKI_OIDC_PROVIDERS', value: 'entra' }
        { name: 'PROWIKI_OIDC_ENTRA_TYPE', value: 'entra' }
        { name: 'PROWIKI_OIDC_ENTRA_NAME', value: 'Microsoft' }
        { name: 'PROWIKI_OIDC_ENTRA_TENANT_ID', value: entraTenantId }
        { name: 'PROWIKI_OIDC_ENTRA_CLIENT_ID', value: entraClientId }
        { name: 'PROWIKI_OIDC_ENTRA_CLIENT_SECRET', secretRef: 'oidc-entra-client-secret' }
      ]
    : [],
  extraEnv,
  map(extraSecretEnv, s => { name: s.name, secretRef: s.secretName })
)

resource app 'Microsoft.App/containerApps@2024-03-01' = {
  name: appName
  location: location
  tags: tags
  identity: {
    type: 'UserAssigned'
    userAssignedIdentities: {
      '${appIdentity.id}': {}
    }
  }
  dependsOn: [
    attachmentsStorage
  ]
  properties: {
    environmentId: environment.id
    workloadProfileName: 'Consumption'
    configuration: {
      activeRevisionsMode: 'Single'
      secrets: secrets
      ingress: {
        external: true
        targetPort: 8080
        transport: 'auto'
        allowInsecure: false
        customDomains: empty(customDomainName)
          ? []
          : [
              {
                name: customDomainName
                bindingType: customDomainCertificateBound ? 'SniEnabled' : 'Disabled'
                certificateId: customDomainCertificateBound ? certificateId : null
              }
            ]
      }
    }
    template: {
      containers: [
        {
          name: 'prowiki'
          image: image
          resources: {
            cpu: json(cpu)
            memory: memory
          }
          env: env
          probes: [
            {
              type: 'Startup'
              httpGet: { path: '/healthz', port: 8080 }
              periodSeconds: 5
              failureThreshold: 30
            }
            {
              type: 'Liveness'
              httpGet: { path: '/healthz', port: 8080 }
              periodSeconds: 30
              failureThreshold: 3
            }
            {
              type: 'Readiness'
              httpGet: { path: '/readyz', port: 8080 }
              periodSeconds: 10
              failureThreshold: 3
            }
          ]
          volumeMounts: mountAttachments
            ? [
                {
                  volumeName: 'attachments'
                  mountPath: attachmentDir
                }
              ]
            : []
        }
      ]
      volumes: mountAttachments
        ? [
            {
              name: 'attachments'
              storageType: 'AzureFile'
              storageName: 'attachments'
              // The image runs as the distroless nonroot user (65532).
              mountOptions: 'uid=65532,gid=65532,dir_mode=0750,file_mode=0640,nobrl'
            }
          ]
        : []
      scale: {
        minReplicas: minReplicas
        maxReplicas: maxReplicas
      }
    }
  }
}

// Free managed certificate for the custom domain. Needs the DNS records from
// docs/azure.md (CNAME and asuid TXT) before the first deploy with a domain.
resource certificate 'Microsoft.App/managedEnvironments/managedCertificates@2024-03-01' = if (!empty(customDomainName)) {
  parent: environment
  name: certificateName
  location: location
  tags: tags
  dependsOn: [
    app
  ]
  properties: {
    subjectName: customDomainName
    domainControlValidation: 'CNAME'
  }
}

output appName string = app.name
output defaultFqdn string = app.properties.configuration.ingress.fqdn
output url string = 'https://${publicHost}'
output customDomainVerificationId string = app.properties.customDomainVerificationId
output staticIp string = environment.properties.staticIp
