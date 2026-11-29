@description('Name of the Cosmos DB Account to grant data access on. Empty when Cosmos is disabled.')
param cosmosAccountName string = ''

@description('Switch to enable/disable the Cosmos DB data plane role assignment.')
param cosmosEnabled bool

@description('Principal ID of the Function App system-assigned managed identity.')
param functionAppPrincipalId string

resource cosmosAccount 'Microsoft.DocumentDB/databaseAccounts@2026-03-15' existing = if (cosmosEnabled) {
  name: cosmosAccountName
}

// Built-in Azure RBAC Roles
//See https://learn.microsoft.com/en-us/azure/role-based-access-control/built-in-roles
var roles = [
  'Key Vault Secrets User'
  'Monitoring Metrics Publisher'
  'Storage Blob Data Contributor'
  'Storage Queue Data Contributor' // Required for identity-based AzureWebJobsStorage
  'Storage Table Data Contributor' // Required for identity-based AzureWebJobsStorage
]

resource roleAssignments 'Microsoft.Authorization/roleAssignments@2022-04-01' = [
  for role in roles: {
    name: guid(functionAppPrincipalId, resourceGroup().id, roleDefinitions(role).roleDefinitionId)
    scope: resourceGroup()
    properties: {
      principalId: functionAppPrincipalId
      principalType: 'ServicePrincipal'
      roleDefinitionId: roleDefinitions(role).id
    }
  }
]

// Cosmos DB uses its own data-plane RBAC system rather than Azure RBAC
// See: https://learn.microsoft.com/en-us/azure/cosmos-db/how-to-connect-role-based-access-control
resource cosmosSqlRbacRoleDefinition 'Microsoft.DocumentDB/databaseAccounts/sqlRoleDefinitions@2026-03-15' existing = if (cosmosEnabled) {
  parent: cosmosAccount
  name: '00000000-0000-0000-0000-000000000002' // Cosmos DB Built-in Data Contributor
}

resource cosmosSqlRbacRoleAssignment 'Microsoft.DocumentDB/databaseAccounts/sqlRoleAssignments@2026-03-15' = if (cosmosEnabled) {
  parent: cosmosAccount
  name: guid(functionAppPrincipalId, cosmosAccount.id, cosmosSqlRbacRoleDefinition.id)
  properties: {
    principalId: functionAppPrincipalId
    roleDefinitionId: cosmosSqlRbacRoleDefinition.id
    scope: cosmosAccount.id
  }
}
