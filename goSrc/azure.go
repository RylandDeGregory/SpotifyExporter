package main

import (
	"context"
	"fmt"
	"os"

	azIdentity "github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	azCosmos "github.com/Azure/azure-sdk-for-go/sdk/data/azcosmos"
	azBlob "github.com/Azure/azure-sdk-for-go/sdk/storage/azblob"
)

// CosmosDocument is a JSON document and its ID; every container is partitioned on /id, so ID is also the partition key.
type CosmosDocument struct {
	ID   string
	Body []byte
}

func GetAzureCredential() (*azIdentity.DefaultAzureCredential, error) {
	// NewDefaultAzureCredential() uses AZ CLI in local dev and Managed Identity in production
	cred, err := azIdentity.NewDefaultAzureCredential(nil)
	if err != nil {
		return nil, fmt.Errorf("getting Azure access token: %w", err)
	}

	return cred, nil
}

func GetAzureBlobServiceClient() (*azBlob.Client, error) {
	// Attempt authentication via Connection String first to satisfy local dev / emulator
	if connectionString := os.Getenv("AZURE_STORAGE_CONNECTION_STRING"); connectionString != "" {
		return azBlob.NewClientFromConnectionString(connectionString, nil)
	}

	cred, err := GetAzureCredential()
	if err != nil {
		return nil, err
	}

	// Authenticate using Entra ID in production
	return azBlob.NewClient(os.Getenv("AZURE_STORAGE_ACCOUNT_URL"), cred, nil)
}

func GetCosmosContainerClient(containerName string) (*azCosmos.ContainerClient, error) {
	endpoint := os.Getenv("AZURE_COSMOS_ACCOUNT_URL")
	databaseName := os.Getenv("AZURE_COSMOS_DATABASE_NAME")
	var client *azCosmos.Client

	// Attempt authentication via key first to satisfy local dev / emulator
	if key := os.Getenv("AZURE_COSMOS_KEY"); key != "" {
		keyCredential, err := azCosmos.NewKeyCredential(key)
		if err != nil {
			return nil, fmt.Errorf("creating Cosmos key credential: %w", err)
		}

		client, err = azCosmos.NewClientWithKey(endpoint, keyCredential, nil)
	} else {
		cred, err := GetAzureCredential()
		if err != nil {
			return nil, err
		}

		// Authenticate using Entra ID in production
		client, err = azCosmos.NewClient(endpoint, cred, nil)
	}

	return client.NewContainer(databaseName, containerName)
}

func UploadBlobBuffer(ctx context.Context, blobClient *azBlob.Client, containerName, blobName string, data []byte) error {
	_, err := blobClient.UploadBuffer(ctx, containerName, blobName, data, nil)
	if err != nil {
		return fmt.Errorf("uploading blob %q to Azure Storage: %w", blobName, err)
	}

	return nil
}

func UploadCosmosDocument(ctx context.Context, containerClient *azCosmos.ContainerClient, id string, document []byte) error {
	_, err := containerClient.UpsertItem(ctx, azCosmos.NewPartitionKeyString(id), document, nil)
	if err != nil {
		return fmt.Errorf("uploading document %q to Cosmos: %w", id, err)
	}

	return nil
}
