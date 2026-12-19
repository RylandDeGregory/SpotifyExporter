package main

import (
	"context"
	"strings"
	"testing"
)

func TestNewAzureServiceContextCosmosEnabled(t *testing.T) {
	t.Setenv("AZURE_STORAGE_CONNECTION_STRING", "AccountName=test;AccountKey=dGVzdA==;BlobEndpoint=http://127.0.0.1:10000/test;")
	t.Setenv("AZURE_COSMOS_KEY", "dGVzdA==")

	for _, test := range []struct {
		name       string
		enabled    string
		endpoint   string
		wantCosmos bool
		wantError  bool
	}{
		{name: "disabled without Cosmos configuration", enabled: "false"},
		{name: "disabled with invalid Cosmos endpoint", enabled: "false", endpoint: "%"},
		{name: "enabled with Cosmos configuration", enabled: "true", endpoint: "https://127.0.0.1:8081", wantCosmos: true},
		{name: "enabled without Cosmos endpoint", enabled: "true", wantError: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("COSMOS_ENABLED", test.enabled)
			t.Setenv("AZURE_COSMOS_ACCOUNT_URL", test.endpoint)

			az, err := newAzureServiceContext()
			if err != nil {
				if !test.wantError {
					t.Fatal(err)
				}
				if !strings.Contains(err.Error(), "AZURE_COSMOS_ACCOUNT_URL") {
					t.Fatalf("expected a missing Cosmos endpoint error, got %v", err)
				}
				return
			}
			if az.cosmosClient != nil {
				t.Cleanup(az.cosmosClient.Close)
			}
			if test.wantError {
				t.Fatal("expected missing Cosmos configuration to fail when enabled")
			}
			if az.blobClient == nil {
				t.Fatal("expected Blob client to be initialized")
			}
			if (az.cosmosClient != nil) != test.wantCosmos {
				t.Fatalf("Cosmos client initialized = %t, want %t", az.cosmosClient != nil, test.wantCosmos)
			}
		})
	}
}

func TestUploadCosmosDocumentsDisabled(t *testing.T) {
	az := &azureServiceContext{}
	err := az.uploadCosmosDocuments(context.Background(), "Library", []cosmosDocument{
		{ID: "track", Body: []byte(`{"id":"track"}`)},
	}, 1)
	if err == nil || !strings.Contains(err.Error(), "COSMOS_ENABLED=true") {
		t.Fatalf("expected an actionable disabled Cosmos error, got %v", err)
	}
}
