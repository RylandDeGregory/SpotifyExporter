@description('The Azure Region to deploy the resources into.')
param location string

@description('Resource ID of the Log Analytics Workspace for diagnostics.')
param logAnalyticsWorkspaceId string

@description('Switch to enable/disable DiagnosticSettings for the resources.')
param logsEnabled bool

@description('Storage Account name.')
param storageAccountName string

@description('Switch to enable/disable provisioning of the container for CSV exports.')
param storageExportEnabled bool

@description('Resource ID of the Function App integration subnet allowed through the storage firewall.')
param subnetId string

var deploymentStorageContainerName = 'app-package'
var exportStorageContainerName = 'spotify'

resource storageAccount 'Microsoft.Storage/storageAccounts@2026-04-01' = {
  name: storageAccountName
  location: location
  kind: 'StorageV2'
  properties: {
    allowBlobPublicAccess: false
    allowSharedKeyAccess: false
    minimumTlsVersion: 'TLS1_2'
    networkAcls: {
      bypass: 'None'
      defaultAction: 'Deny'
      virtualNetworkRules: [
        {
          action: 'Allow'
          id: subnetId
        }
      ]
    }
    publicNetworkAccess: 'Enabled'
    supportsHttpsTrafficOnly: true
  }
  sku: {
    name: 'Standard_LRS'
  }

  resource blobService 'blobServices' = {
    name: 'default'
    properties: {}

    resource deploymentContainer 'containers' = {
      name: deploymentStorageContainerName
      properties: {
        publicAccess: 'None'
      }
    }

    resource exportContainer 'containers' = if (storageExportEnabled) {
      name: exportStorageContainerName
      properties: {
        publicAccess: 'None'
      }
    }
  }
}

resource blobServiceDiagnosticSettings 'Microsoft.Insights/diagnosticSettings@2021-05-01-preview' = if (logsEnabled) {
  name: 'All Logs and Metrics'
  scope: storageAccount::blobService
  properties: {
    logs: [
      {
        categoryGroup: 'allLogs'
        enabled: true
      }
    ]
    metrics: [
      {
        category: 'Transaction'
        enabled: true
      }
    ]
    workspaceId: logAnalyticsWorkspaceId
  }
}

output storageAccountId string = storageAccount.id
output storageAccountName string = storageAccount.name
output deploymentStorageContainerUrl string = '${storageAccount.properties.primaryEndpoints.blob}${deploymentStorageContainerName}'
