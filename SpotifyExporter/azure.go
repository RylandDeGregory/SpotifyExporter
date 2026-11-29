package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	azIdentity "github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	azCosmos "github.com/Azure/azure-sdk-for-go/sdk/data/azcosmos"
	azBlob "github.com/Azure/azure-sdk-for-go/sdk/storage/azblob"
)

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

// newAzureBlobServiceClient creates an [azBlob.Client].
//
// It uses a connection string when one is configured and otherwise uses the
// default Azure credential.
func newAzureBlobServiceClient() (*azBlob.Client, error) {
	// Prefer a connection string for use with the Azurite emulator.
	if connectionString := os.Getenv("AZURE_STORAGE_CONNECTION_STRING"); connectionString != "" {
		return azBlob.NewClientFromConnectionString(connectionString, nil)
	}

	cred, err := newAzureCredential()
	if err != nil {
		return nil, err
	}

	// Authenticate with Microsoft Entra ID.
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

// newCosmosContainerClient creates an [azCosmos.ContainerClient].
//
// It uses an account key when one is configured and otherwise uses the default
// Azure credential.
func newCosmosContainerClient(containerName string) (*azCosmos.ContainerClient, error) {
	endpoint := os.Getenv("AZURE_COSMOS_ACCOUNT_URL")
	databaseName := os.Getenv("AZURE_COSMOS_DATABASE_NAME")
	var client *azCosmos.Client

	// Prefer an account key for use with the Cosmos emulator.
	if key := os.Getenv("AZURE_COSMOS_KEY"); key != "" {
		keyCredential, err := azCosmos.NewKeyCredential(key)
		if err != nil {
			return nil, fmt.Errorf("creating Cosmos key credential: %w", err)
		}

		client, err = azCosmos.NewClientWithKey(endpoint, keyCredential, cosmosClientOptions())
		if err != nil {
			return nil, fmt.Errorf("creating Cosmos key client: %w", err)
		}
	} else {
		cred, err := newAzureCredential()
		if err != nil {
			return nil, err
		}

		// Authenticate with Microsoft Entra ID.
		client, err = azCosmos.NewClient(endpoint, cred, cosmosClientOptions())
		if err != nil {
			return nil, fmt.Errorf("creating Cosmos client: %w", err)
		}
	}

	return client.NewContainer(databaseName, containerName)
}

// uploadBlobBuffer uploads data to an Azure Blob Storage container.
func uploadBlobBuffer(ctx context.Context, containerName, blobName string, data []byte) error {
	blobClient, err := newAzureBlobServiceClient()
	if err != nil {
		return fmt.Errorf("creating Azure Blob service client: %w", err)
	}

	_, err = blobClient.UploadBuffer(ctx, containerName, blobName, data, nil)
	if err != nil {
		return fmt.Errorf("uploading blob %q to Azure Storage: %w", blobName, err)
	}

	return nil
}

// uploadCosmosDocument uploads a document to an Azure Cosmos DB container.
func uploadCosmosDocument(ctx context.Context, containerName, id string, document []byte) error {
	containerClient, err := newCosmosContainerClient(containerName)
	if err != nil {
		return fmt.Errorf("creating Cosmos container client: %w", err)
	}
	_, err = containerClient.UpsertItem(ctx, azCosmos.NewPartitionKeyString(id), document, nil)
	if err != nil {
		return fmt.Errorf("uploading document %q to Cosmos: %w", id, err)
	}

	return nil
}
