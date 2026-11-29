@description('Application Insights connection string.')
param appInsightsConnectionString string

@description('Flex Consumption plan name.')
param appServicePlanName string

@description('Cosmos DB Account name. Empty when Cosmos is disabled.')
param cosmosAccountName string

@description('Cosmos DB SQL database name. Empty when Cosmos is disabled.')
param cosmosDatabaseName string

@description('Switch to enable/disable exporting to a Cosmos DB NoSQL Account.')
param cosmosEnabled bool

@description('Blob container URL used by Flex Consumption One Deploy.')
param deploymentStorageContainerUrl string

@description('Function App name.')
param functionAppName string

@description('Memory allocated to each Flex Consumption instance in MB.')
@allowed([512, 1024, 2048, 4096])
param instanceMemoryMB int = 512

@description('URI of the Key Vault holding the Spotify secrets.')
param keyVaultUri string

@description('The Azure Region to deploy the resources into.')
param location string

@description('Function App managed identity name.')
param managedIdentityName string

@description('Maximum Flex Consumption scale-out instance count.')
@minValue(1)
@maxValue(1000)
param maximumInstanceCount int = 5

@description('Name of the Storage Account used for AzureWebJobsStorage.')
param storageAccountName string

@description('Switch to enable/disable exporting CSVs to Azure Blob Storage.')
param storageExportEnabled bool

@description('Resource ID of the delegated Flex Consumption integration subnet.')
param subnetId string

resource cosmosAccount 'Microsoft.DocumentDB/databaseAccounts@2026-03-15' existing = if (cosmosEnabled) {
  name: cosmosAccountName
}

resource storageAccount 'Microsoft.Storage/storageAccounts@2026-04-01' existing = {
  name: storageAccountName
}

resource appServicePlan 'Microsoft.Web/serverfarms@2024-04-01' = {
  name: appServicePlanName
  location: location
  kind: 'functionapp'
  properties: {
    reserved: true
  }
  sku: {
    name: 'FC1'
    tier: 'FlexConsumption'
  }
}

resource managedIdentity 'Microsoft.ManagedIdentity/userAssignedIdentities@2023-01-31' = {
  name: managedIdentityName
  location: location
}

resource functionApp 'Microsoft.Web/sites@2024-04-01' = {
  name: functionAppName
  location: location
  identity: {
    type: 'UserAssigned'
    userAssignedIdentities: {
      '${managedIdentity.id}': {}
    }
  }
  kind: 'functionapp,linux'
  properties: {
    functionAppConfig: {
      deployment: {
        storage: {
          authentication: {
            type: 'UserAssignedIdentity'
            userAssignedIdentityResourceId: managedIdentity.id
          }
          type: 'blobContainer'
          value: deploymentStorageContainerUrl
        }
      }
      runtime: {
        name: 'go'
        version: '1.0'
      }
      scaleAndConcurrency: {
        instanceMemoryMB: instanceMemoryMB
        maximumInstanceCount: maximumInstanceCount
      }
    }
    httpsOnly: true
    keyVaultReferenceIdentity: managedIdentity.id
    serverFarmId: appServicePlan.id
    siteConfig: {
      minTlsVersion: '1.2'
      vnetRouteAllEnabled: true
    }
    virtualNetworkSubnetId: subnetId
  }

  resource appSettings 'config' = {
    name: 'appsettings'
    properties: {
      APPLICATIONINSIGHTS_AUTHENTICATION_STRING: 'ClientId=${managedIdentity.properties.clientId};Authorization=AAD'
      APPLICATIONINSIGHTS_CONNECTION_STRING: appInsightsConnectionString
      AZURE_CLIENT_ID: managedIdentity.properties.clientId
      AZURE_COSMOS_ACCOUNT_URL: cosmosAccount.?properties.documentEndpoint ?? ''
      AZURE_COSMOS_DATABASE_NAME: cosmosDatabaseName
      AZURE_STORAGE_ACCOUNT_URL: storageAccount.properties.primaryEndpoints.blob
      AzureWebJobsStorage__accountName: storageAccountName
      AzureWebJobsStorage__clientId: managedIdentity.properties.clientId
      AzureWebJobsStorage__credential: 'managedidentity'
      COSMOS_ENABLED: '${cosmosEnabled}'
      FUNCTIONS_EXTENSION_VERSION: '~4'
      PLAYLIST_TYPE: 'User'
      SPOTIFY_CLIENT_ID: '@Microsoft.KeyVault(SecretUri=${keyVaultUri}secrets/Spotify-ClientId/)'
      SPOTIFY_CLIENT_SECRET: '@Microsoft.KeyVault(SecretUri=${keyVaultUri}secrets/Spotify-ClientSecret/)'
      SPOTIFY_REFRESH_TOKEN: '@Microsoft.KeyVault(SecretUri=${keyVaultUri}secrets/Spotify-RefreshToken/)'
      STORAGE_ENABLED: '${storageExportEnabled}'
    }
  }

  resource ftpPublishingCredentials 'basicPublishingCredentialsPolicies' = {
    name: 'ftp'
    properties: {
      allow: false
    }
  }

  resource scmPublishingCredentials 'basicPublishingCredentialsPolicies' = {
    name: 'scm'
    properties: {
      allow: false
    }
  }
}

output functionAppId string = functionApp.id
output functionAppName string = functionApp.name
output managedIdentityClientId string = managedIdentity.properties.clientId
output managedIdentityPrincipalId string = managedIdentity.properties.principalId
