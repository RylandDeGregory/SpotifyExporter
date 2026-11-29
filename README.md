# SpotifyExporter

This repo contains a set of Go Azure Functions that export Spotify user data, including playlists, the user's library, and followed artists, to CSV files in Azure Blob Storage or documents in Azure Cosmos DB.

The Go application is located in [SpotifyExporter/](SpotifyExporter). It runs on a Linux [Azure Functions Flex Consumption plan](https://learn.microsoft.com/azure/azure-functions/flex-consumption-plan). Application releases use One Deploy, with each runnable package stored in a dedicated blob container.

The **SpotifyExporter** application requires the creation of 3 secrets in order to configure the Azure Function to export your Spotify library:

* Spotify Developer Application Client ID
* Spotify Developer Application Client Secret
* Spotify User OAuth 2 Refresh Token

## Spotify Web API Authorization

### Register Spotify Developer Application

Users must obtain a Client ID and Client Secret by registering a [Spotify App](https://developer.spotify.com/documentation/general/guides/app-settings/), as well as an OAuth 2 Refresh token using the [Authorization Code Flow](https://developer.spotify.com/documentation/general/guides/authorization-guide/#authorization-code-flow).

> If you don't know what to use as a Redirect URI, `http://127.0.0.1:8080/spotifyexporter` is a good default.

Once you have created your app, use the `Client ID`, `Client Secret`, and `Redirect URI` as the parameters for [Get-SpotifyRefreshToken.ps1](auth/Get-SpotifyRefreshToken.ps1) in the following section.

### Obtain Refresh Token for a Spotify user

1. Download this repo to your local machine by clicking the Green **Code** button and choosing **Download ZIP**.
2. Unzip the repository ZIP to any folder on your computer.
3. Install or open PowerShell.
    * If you have a Windows computer, launch it by pressing <kbd>Win</kbd> + <kbd>R</kbd> and typing **powershell**.
    * If you have a MacOS or Linux computer, install [PowerShell](https://learn.microsoft.com/en-us/powershell/scripting/install/install-powershell). Launch PowerShell by pressing <kbd>Cmd</kbd> + <kbd>Space</kbd> and typing **PowerShell**.
4. Navigate to the folder where you extracted the repository ZIP using the `cd` command.
    * *Example:* `cd ./Downloads/SpotifyExporter`.
5. Execute the `Get-SpotifyRefreshToken.ps1` script using the values obtained from your Spotify Developer Application.
    * *Example:*

```powershell
./auth/Get-SpotifyRefreshToken.ps1 -ClientId 'c0b51074872b4822b30fe887ce857b47' -ClientSecret '397c93a60153496abbc1458ac1978655' -RedirectUri 'http://127.0.0.1:8080/spotifyexporter'
```

The user's default web browser will open and request them to sign into Spotify, granting read access to their profile for the Spotify Developer Application they registered.

> Users can also execute `Get-SpotifyRefreshToken.ps1` with the `-ManualAuth` switch parameter to prevent the web browser automatically opening. This method will prompt the user to paste a URL into their web browser manually, and then paste the redirect URL into the PowerShell console.

After completing the login process, the user will receive an OAuth 2 Refresh Token in their PowerShell console. **This Refresh Token should be treated as a secret and stored in a safe place**. It will be required in the next step: Azure Resource Manager Custom Deployment.

## Function App deployment

The workflow in [.github/workflows/ci-cd.yaml](.github/workflows/ci-cd.yaml) runs `func pack` from [SpotifyExporter/](SpotifyExporter) to create a ZIP archive containing the compiled Go binary and the Azure Functions `host.json`. Because `local.settings.json` is not checked in, the workflow sets `FUNCTIONS_WORKER_RUNTIME=native` on that step so `func pack` can determine the worker runtime.

Deploying [infra/main.bicep](infra/main.bicep) provisions or updates Azure resources only. It does not compile, package, upload, or activate the Go application; that requires a separate package deployment such as the workflow's Flex Consumption One Deploy step.

Its build job publishes the compiled template and function package as a deployment artifact. Pull requests stop after the build job. Push deployments and manual runs continue by downloading that artifact, authenticating to Azure with GitHub OIDC, applying infrastructure changes in incremental mode, and publishing through the Flex Consumption One Deploy API. A manual run must use a branch authorized by the deployment identity's federated credential.

Flex Consumption stores the active zip in the `app-package` container created by [storage.bicep](infra/modules/storage.bicep). The Function App accesses that container using its user-assigned managed identity. Both SCM and FTP basic publishing credentials are disabled; CI deploys with OIDC and does not require storage keys or a publish profile.

### Configure GitHub Actions

The `cicdEnabled` Bicep parameter defaults to `true`. When enabled, the `cicd` module creates a user-assigned deployment identity, a GitHub OIDC federated credential, and a resource-group Owner role assignment. The credential subject is derived from the `githubOwner`, `githubRepository`, and `githubBranch` parameters.

Configure these GitHub Actions secrets after deploying the infrastructure with CI/CD enabled:

| Secret | Value |
| --- | --- |
| `AZURE_CLIENT_ID` | `githubActionsClientId` deployment output |
| `AZURE_TENANT_ID` | `tenantId` deployment output |
| `AZURE_SUBSCRIPTION_ID` | Azure subscription ID containing the Function App |
| `AZURE_RESOURCE_GROUP` | Existing resource group containing the deployment |
| `AZURE_UNIQUE_SUFFIX` | The `uniqueSuffix` value used for the Bicep deployment |

The workflow deploys to the Function App named `func-spotifyexp-<AZURE_UNIQUE_SUFFIX>`. The infrastructure step passes, `githubBranch`, `githubOwner`, `githubRepository`, `keyVaultSecretsEnabled=false`, and `uniqueSuffix` inline. Existing Key Vault secrets are therefore left unchanged during CI deployments.

Retrieve the deployment outputs with:

```azurecli
az deployment group show --resource-group <RESOURCE_GROUP> --name <DEPLOYMENT_NAME> --query properties.outputs
```

The Function App uses the Go runtime stack (`go` version `1.0`) configured in [compute.bicep](infra/modules/compute.bicep). This Azure Functions stack version is separate from the Go compiler version declared in [SpotifyExporter/go.mod](SpotifyExporter/go.mod).

## Deploy SpotifyExporter resources to Azure

[![Deploy to Azure](https://aka.ms/deploytoazurebutton)](https://portal.azure.com/#create/Microsoft.Template/uri/https%3A%2F%2Fraw.githubusercontent.com%2FRylandDeGregory%2FSpotifyExporter%2Fmaster%2Finfra%2Fmain.json)

Use the exact Bicep parameter names below. Provide non-empty `spotifyClientId`, `spotifyClientSecret`, and `spotifyRefreshToken` values obtained above. The `githubBranch`, `githubOwner`, and `githubRepository` parameters have no defaults and must also be supplied to the top-level template, including when `cicdEnabled=false`.

| Bicep parameter | Default | Purpose |
| --- | --- | --- |
| `cicdEnabled` | `true` | Create or update the GitHub Actions deployment identity, OIDC credential, and role assignment. |
| `cosmosEnabled` | `false` | Provision Cosmos DB, create the export containers, and enable Cosmos export. |
| `cosmosFreeTierEnabled` | `true` | Use the Cosmos DB free tier with 1000 RU/s of provisioned throughput shared across the containers. When `false`, the account is serverless. The account type cannot be changed in place, so changing this on an existing Cosmos account requires deleting and recreating it. |
| `keyVaultSecretsEnabled` | `true` | Create or update the three Spotify secrets. Set to `false` on re-deployments to preserve existing secret values. |
| `logsEnabled` | `false` | Create Log Analytics diagnostic settings. This incurs additional Log Analytics cost. |
| `storageExportEnabled` | `true` | Provision the `spotify` Blob container and enable CSV export. |

The Function App integrates with a delegated subnet that has Storage and Key Vault service endpoints. Both services default-deny network access and allow the integration subnet. Service endpoints keep traffic on the Azure backbone and avoid private endpoint charges, but the services retain public DNS endpoints.

The Function App receives `AZURE_STORAGE_ACCOUNT_URL`, `AZURE_COSMOS_ACCOUNT_URL`, `AZURE_COSMOS_DATABASE_NAME`, and `AZURE_CLIENT_ID` so the Go Azure SDK clients use the application managed identity.

## Local Development

### Prerequisites

Install:

* [Go 1.27.4](https://go.dev/dl/) or the version declared in [SpotifyExporter/go.mod](SpotifyExporter/go.mod)
* [Azure Functions Core Tools 4](https://learn.microsoft.com/azure/azure-functions/functions-run-local) version 4.16.1 or later
* [Docker](https://docs.docker.com/get-docker/) with Docker Compose

The Azure Functions Go worker uses `FUNCTIONS_WORKER_RUNTIME=native`. Create an untracked `SpotifyExporter/local.settings.json` with the required Functions settings and Spotify credentials before running locally. It is ignored by Git and excluded from deployment packages.

Set `SPOTIFY_CLIENT_ID`, `SPOTIFY_CLIENT_SECRET`, `SPOTIFY_REFRESH_TOKEN`, `STORAGE_ENABLED`, and `COSMOS_ENABLED` in the `Values` object.

For emulator-backed development, also configure `AZURE_STORAGE_CONNECTION_STRING` for Azurite and `AZURE_COSMOS_ACCOUNT_URL`, `AZURE_COSMOS_DATABASE_NAME`, and `AZURE_COSMOS_KEY` for the Cosmos emulator.

Verify the required tools:

```powershell
go version
func --version
```

Start the local Azure emulators from the repository root:

```powershell
docker compose up -d
```

This stack runs both the Linux Cosmos DB vNext emulator and Azurite for local Blob, Queue, and Table storage:

* Cosmos DB emulator: `http://localhost:8081`
* Cosmos DB Data Explorer: `http://localhost:1234`
* Azurite Blob service: `http://127.0.0.1:10000`
* Azurite Queue service: `http://127.0.0.1:10001`
* Azurite Table service: `http://127.0.0.1:10002`

With the emulators running, restore the Go dependencies and start the Functions host:

```powershell
cd SpotifyExporter
go mod download
func start
```

This uses the local settings for the Functions host, which should point at the Cosmos emulator and the Azurite storage emulator for development. Stop the stack with `docker compose down`. To remove the stored emulator data as well, use `docker compose down -v`.

`func start` automatically runs `go build -o bin/app .` for the local operating system. To create the same deployable Linux x64 package that CI creates, run:

```powershell
cd SpotifyExporter
func pack
```

The generated ZIP contains `host.json` and the Linux x64 `app` executable. It can be inspected before deployment. Do not deploy `local.settings.json`; it is ignored by `.funcignore` and contains local development configuration.

### What gets deployed

The infrastructure is defined in [infra/main.bicep](infra/main.bicep), which orchestrates multiple focused modules:

| Module | Resources |
| --- | --- |
| [cicd.bicep](infra/modules/cicd.bicep) | (if `cicdEnabled=true`) GitHub Actions deployment identity, OIDC credential, and resource group Owner role |
| [compute.bicep](infra/modules/compute.bicep) | Flex Consumption plan, Function App, and application managed identity |
| [cosmos.bicep](infra/modules/cosmos.bicep) | (if `cosmosEnabled=true`) Cosmos DB NoSQL account, database, and containers |
| [keyvault.bicep](infra/modules/keyvault.bicep) | Key Vault and, if `keyVaultSecretsEnabled=true`, the three Spotify secrets |
| [monitoring.bicep](infra/modules/monitoring.bicep) | Log Analytics Workspace and Application Insights |
| [network.bicep](infra/modules/network.bicep) | Virtual network and delegated Flex Consumption integration subnet |
| [rbac.bicep](infra/modules/rbac.bicep) | Azure RBAC and Cosmos SQL RBAC Role assignments for the Function App managed identity |
| [storage.bicep](infra/modules/storage.bicep) | Network-restricted Storage Account, `app-package` deployment container, Functions host state, and the `spotify` export container when enabled |

To deploy from the CLI:

```azurecli
az deployment group create `
  --resource-group <RESOURCE_GROUP> `
  --template-file infra/main.bicep `
  --parameters `
    cicdEnabled=false `
    githubBranch='master' `
    githubOwner='RylandDeGregory' `
    githubRepository='SpotifyExporter' `
    spotifyClientId='<CLIENT_ID>' `
    spotifyClientSecret='<CLIENT_SECRET>' `
    spotifyRefreshToken='<REFRESH_TOKEN>' `
    uniqueSuffix='<UNIQUE_SUFFIX>'
```

This CLI command provisions or updates Azure infrastructure only. It does not build or publish the Go application. The repository's workflow performs the separate `func pack` and Flex Consumption One Deploy steps on an authorized `master` push or an appropriately trusted manual run.

### Manual application deployment

To publish the application without GitHub Actions, run the following from [SpotifyExporter/](SpotifyExporter). The commands compile the Go worker for Linux x64 and deploy it to Functions Flex Consumption:

```powershell
az login
cd SpotifyExporter
func azure functionapp publish func-spotifyexp-<UNIQUE_SUFFIX>
```

Do not use the Azure VS Code extension's **Deploy to Function App...**. It triggers a remote build that leaves the Function App with no functions.

## Contact and Contribute

If you run into any problems with this repo, or if you have any questions, please open an issue.
