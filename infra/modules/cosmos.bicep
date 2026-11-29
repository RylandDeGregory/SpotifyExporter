@description('Names of the Cosmos DB containers to create.')
param containerNames array

@description('Cosmos DB Account name.')
param cosmosAccountName string

@description('Switch to enable/disable Free Tier for the Cosmos DB Account.')
param cosmosFreeTierEnabled bool

@description('Name of the Cosmos DB SQL database.')
param databaseName string

@description('The Azure Region to deploy the resources into.')
param location string

@description('Resource ID of the Log Analytics Workspace for diagnostics.')
param logAnalyticsWorkspaceId string

@description('Switch to enable/disable DiagnosticSettings for the resources.')
param logsEnabled bool

@description('Resource ID of the Function App integration subnet allowed through the Cosmos DB firewall.')
param subnetId string

resource cosmosAccount 'Microsoft.DocumentDB/databaseAccounts@2026-03-15' = {
  name: toLower(cosmosAccountName)
  location: location
  properties: {
    capabilities: cosmosFreeTierEnabled
      ? []
      : [
          {
            name: 'EnableServerless'
          }
        ]
    consistencyPolicy: {
      defaultConsistencyLevel: 'Session'
    }
    databaseAccountOfferType: 'Standard'
    disableLocalAuth: true
    enableFreeTier: cosmosFreeTierEnabled
    isVirtualNetworkFilterEnabled: true
    locations: [
      {
        locationName: location
      }
    ]
    networkAclBypass: 'None'
    publicNetworkAccess: 'Enabled'
    virtualNetworkRules: [
      {
        id: subnetId
      }
    ]
  }

  resource cosmosDatabase 'sqlDatabases' = {
    name: databaseName
    properties: {
      options: cosmosFreeTierEnabled
        ? {
            throughput: 1000
          }
        : {}
      resource: {
        id: databaseName
      }
    }

    resource cosmosContainers 'containers' = [
      for containerName in containerNames: {
        name: containerName
        properties: {
          resource: {
            id: containerName
            indexingPolicy: {
              automatic: true
              excludedPaths: [
                {
                  path: '/_etag/?'
                }
              ]
              includedPaths: [
                {
                  path: '/*'
                }
              ]
              indexingMode: 'consistent'
            }
            partitionKey: {
              kind: 'Hash'
              paths: [
                '/id'
              ]
            }
          }
        }
      }
    ]
  }
}

resource cosmosDiagnosticSettings 'Microsoft.Insights/diagnosticSettings@2021-05-01-preview' = if (logsEnabled) {
  name: 'All Logs and Metrics'
  scope: cosmosAccount
  properties: {
    logs: [
      {
        categoryGroup: 'allLogs'
        enabled: true
      }
    ]
    metrics: [
      {
        category: 'AllMetrics'
        enabled: true
      }
    ]
    workspaceId: logAnalyticsWorkspaceId
  }
}

output cosmosAccountId string = cosmosAccount.id
output cosmosAccountName string = cosmosAccount.name
