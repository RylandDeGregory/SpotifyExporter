package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	azIdentity "github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	azCosmos "github.com/Azure/azure-sdk-for-go/sdk/data/azcosmos"
	azBlob "github.com/Azure/azure-sdk-for-go/sdk/storage/azblob"
	"golang.org/x/sync/errgroup"
)

type azureServiceContext struct {
	blobClient   *azBlob.Client
	cosmosClient *azCosmos.Client
}

// newAzureServiceContext creates shared Azure clients for enabled export destinations.
func newAzureServiceContext() (*azureServiceContext, error) {
	getAzureCredential := sync.OnceValues(newAzureCredential)
	az := &azureServiceContext{}
	var err error
	if getEnvBoolValue("STORAGE_ENABLED") {
		az.blobClient, err = newBlobServiceClient(getAzureCredential)
		if err != nil {
			return nil, fmt.Errorf("creating Azure Blob client: %w", err)
		}
	}

	if getEnvBoolValue("COSMOS_ENABLED") {
		az.cosmosClient, err = newCosmosClient(getAzureCredential)
		if err != nil {
			return nil, fmt.Errorf("creating Cosmos client: %w", err)
		}
	}

	return az, nil
}

type spotifyExportItem interface {
	spotifyLibraryTrack | spotifyFollowingArtist | spotifyPlaylistTrack | spotifyRecentlyPlayed
}

// cosmosDocument contains a JSON document and its ID.
//
// Every container is partitioned on /id, so ID is also the partition key.
type cosmosDocument struct {
	ID   string
	Body []byte
}

// newAzureCredential creates an [azIdentity.DefaultAzureCredential], which
// selects an authentication method based on the current environment.
func newAzureCredential() (*azIdentity.DefaultAzureCredential, error) {
	cred, err := azIdentity.NewDefaultAzureCredential(nil)
	if err != nil {
		return nil, fmt.Errorf("getting AzureDefaultCredential: %w", err)
	}

	return cred, nil
}

// newBlobServiceClient creates an [azBlob.Client].
//
// It uses a connection string when one is configured and otherwise uses the
// default Azure credential.
func newBlobServiceClient(getCred func() (*azIdentity.DefaultAzureCredential, error)) (*azBlob.Client, error) {
	// Prefer a connection string for use with the Azurite emulator.
	if connectionString := os.Getenv("AZURE_STORAGE_CONNECTION_STRING"); connectionString != "" {
		return azBlob.NewClientFromConnectionString(connectionString, nil)
	}

	// Authenticate with Microsoft Entra ID.
	cred, err := getCred()
	if err != nil {
		return nil, err
	}

	return azBlob.NewClient(os.Getenv("AZURE_STORAGE_ACCOUNT_URL"), cred, nil)
}

// cosmosClientOptions returns client options with a retry budget sized for 429 throttling.
//
// The Cosmos SDK does not retry 429 responses itself; they fall to the generic
// azcore retry policy, which defaults to 3 retries starting at 800ms. Bulk
// exports exceed provisioned RU/s, so retry with exponential backoff for longer.
func cosmosClientOptions() *azCosmos.ClientOptions {
	return &azCosmos.ClientOptions{
		Retry: policy.RetryOptions{
			MaxRetries:    10,
			MaxRetryDelay: 30 * time.Second,
			RetryDelay:    time.Second,
		},
	}
}

// newCosmosClient creates an [azCosmos.Client].
//
// It uses an account key when one is configured and otherwise uses the
// default Azure credential.
func newCosmosClient(getCred func() (*azIdentity.DefaultAzureCredential, error)) (*azCosmos.Client, error) {
	endpoint := os.Getenv("AZURE_COSMOS_ACCOUNT_URL")
	if endpoint == "" {
		return nil, fmt.Errorf("AZURE_COSMOS_ACCOUNT_URL is required for Cosmos exports")
	}

	// Prefer an account key for use with the Cosmos emulator.
	if key := os.Getenv("AZURE_COSMOS_KEY"); key != "" {
		keyCredential, err := azCosmos.NewKeyCredential(key)
		if err != nil {
			return nil, fmt.Errorf("creating Cosmos key credential: %w", err)
		}

		return azCosmos.NewClientWithKey(endpoint, keyCredential, cosmosClientOptions())
	} else {
		// Authenticate with Microsoft Entra ID.
		cred, err := getCred()
		if err != nil {
			return nil, err
		}

		return azCosmos.NewClient(endpoint, cred, cosmosClientOptions())
	}
}

// newCosmosContainerClient creates an [azCosmos.ContainerClient] from cosmosClient.
func newCosmosContainerClient(cosmosClient *azCosmos.Client, containerName string) (*azCosmos.ContainerClient, error) {
	databaseName := os.Getenv("AZURE_COSMOS_DATABASE_NAME")

	return cosmosClient.NewContainer(databaseName, containerName)
}

// uploadBlobBuffer uploads data to an Azure Blob Storage container.
func (a *azureServiceContext) uploadBlobBuffer(ctx context.Context, containerName, blobName string, data []byte) error {
	if a.blobClient == nil {
		return fmt.Errorf("Blob export is disabled; set STORAGE_ENABLED=true to enable")
	}

	_, err := a.blobClient.UploadBuffer(ctx, containerName, blobName, data, nil)
	if err != nil {
		return fmt.Errorf("uploading blob %q to Azure Storage container %q: %w", blobName, containerName, err)
	}

	return nil
}

// uploadCosmosDocuments upserts a slice of documents to an Azure Cosmos DB container.
func (a *azureServiceContext) uploadCosmosDocuments(ctx context.Context, containerName string, documents []cosmosDocument, concurrency int) error {
	if a.cosmosClient == nil {
		return fmt.Errorf("Cosmos export is disabled; set COSMOS_ENABLED=true to enable it")
	}

	containerClient, err := newCosmosContainerClient(a.cosmosClient, containerName)
	if err != nil {
		return fmt.Errorf("creating Cosmos container client: %w", err)
	}

	g, gCtx := errgroup.WithContext(ctx)
	g.SetLimit(concurrency)

	for _, document := range documents {
		g.Go(func() error {
			if _, err := containerClient.UpsertItem(gCtx, azCosmos.NewPartitionKeyString(document.ID), document.Body, nil); err != nil {
				return fmt.Errorf("uploading document %q to Cosmos container %q: %w", document.ID, containerClient.ID(), err)
			}
			return nil
		})
	}

	return g.Wait()
}

// exportToBlob generates CSV data from items and uploads it to Azure Blob Storage.
func exportToBlob[T spotifyExportItem](
	ctx context.Context,
	az *azureServiceContext,
	exportName string,
	items []T,
	generateCSV func(context.Context, []T) (string, error),
) error {
	csvData, err := generateCSV(ctx, items)
	if err != nil {
		return fmt.Errorf("generating CSV for %s: %w", exportName, err)
	}

	blobName := getSpotifyBlobName(exportName)
	if err := az.uploadBlobBuffer(ctx, spotifyBlobContainerName, blobName, []byte(csvData)); err != nil {
		return fmt.Errorf("uploading %s CSV to Azure Blob Storage: %w", exportName, err)
	}

	slog.InfoContext(ctx, "Uploaded CSV to Azure Blob Storage", "export", exportName, "container", spotifyBlobContainerName, "blob", blobName)
	return nil
}

// exportToCosmos generates Cosmos documents from items and upserts them to Azure Cosmos DB.
func exportToCosmos[T spotifyExportItem](
	ctx context.Context,
	az *azureServiceContext,
	exportName string,
	items []T,
	generateDocs func(context.Context, []T) ([]cosmosDocument, error),
) error {
	documents, err := generateDocs(ctx, items)
	if err != nil {
		return fmt.Errorf("generating Cosmos documents for %s: %w", exportName, err)
	}

	if err := az.uploadCosmosDocuments(ctx, exportName, documents, 10); err != nil {
		return fmt.Errorf("uploading %s documents to Cosmos: %w", exportName, err)
	}

	slog.InfoContext(ctx, "Uploaded documents to Cosmos", "container", exportName, "documents", len(documents))
	return nil
}
