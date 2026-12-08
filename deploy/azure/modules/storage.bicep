// Storage account with an Azure Files share for attachments. Container Apps
// mounts the share in the container, and ProWiki's `local` attachment storage
// writes to it. With private networking, the account only accepts traffic from
// the Container Apps subnet.

param location string
param baseName string
param tags object
param shareQuotaGB int
@description('Container Apps subnet; empty to allow every network (key still required).')
param appsSubnetId string = ''

var private = !empty(appsSubnetId)

resource account 'Microsoft.Storage/storageAccounts@2023-05-01' = {
  name: take('st${replace(baseName, '-', '')}${uniqueString(resourceGroup().id)}', 24)
  location: location
  tags: tags
  kind: 'StorageV2'
  sku: {
    name: 'Standard_LRS'
  }
  properties: {
    minimumTlsVersion: 'TLS1_2'
    supportsHttpsTrafficOnly: true
    allowBlobPublicAccess: false
    // Container Apps mounts Azure Files with the account key.
    allowSharedKeyAccess: true
    networkAcls: private
      ? {
          defaultAction: 'Deny'
          bypass: 'AzureServices'
          virtualNetworkRules: [
            {
              id: appsSubnetId
              action: 'Allow'
            }
          ]
        }
      : {
          defaultAction: 'Allow'
          bypass: 'AzureServices'
        }
  }
}

resource fileService 'Microsoft.Storage/storageAccounts/fileServices@2023-05-01' = {
  parent: account
  name: 'default'
  properties: {
    shareDeleteRetentionPolicy: {
      enabled: true
      days: 14
    }
  }
}

resource share 'Microsoft.Storage/storageAccounts/fileServices/shares@2023-05-01' = {
  parent: fileService
  name: 'attachments'
  properties: {
    shareQuota: shareQuotaGB
    accessTier: 'TransactionOptimized'
  }
}

output accountName string = account.name
output shareName string = share.name
