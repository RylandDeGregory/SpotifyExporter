package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
)

// azureExportFollowingName is the Azure Storage blob path prefix and Cosmos container name for followed-artist exports.
const azureExportFollowingName = "Following"

// spotifyFollowingArtist represents the Spotify API response for an artist that the user is following.
type spotifyFollowingArtist struct {
	Name         string `json:"name"`
	ExternalURLs struct {
		Spotify string `json:"spotify"`
	} `json:"external_urls"`
	Genres    []string `json:"genres"`
	Followers struct {
		Total int `json:"total"`
	} `json:"followers"`
	ID string `json:"id"`
}

// azureExportFollowingArtist represents the format for exporting a [spotifyFollowingArtist] to Azure.
type azureExportFollowingArtist struct {
	Name      string `json:"Name"`
	ArtistURL string `json:"ArtistURL"`
	Genres    string `json:"Genres"`
	Followers int    `json:"Followers"`
	ID        string `json:"id"`
}

// toExportFormat converts a [spotifyFollowingArtist] to [azureExportFollowingArtist].
func (a spotifyFollowingArtist) toExportFormat() azureExportFollowingArtist {
	return azureExportFollowingArtist{
		Name:      a.Name,
		ArtistURL: a.ExternalURLs.Spotify,
		Genres:    strings.Join(a.Genres, ", "),
		Followers: a.Followers.Total,
		ID:        a.ID,
	}
}

// fetchFollowedArtists fetches the artists the user follows using accessToken.
// It returns an error if the request fails.
func fetchFollowedArtists(ctx context.Context, accessToken string, pagination bool) ([]spotifyFollowingArtist, error) {
	const endpoint = "me/following"
	query := url.Values{}
	query.Set("type", "artist")

	slog.InfoContext(ctx, "Fetching Spotify followed artists", "url", endpoint)

	response, err := invokeSpotifyAPIRequest[spotifyFollowingArtist](ctx, accessToken, "GET", endpoint, nil, query, pagination)
	if err != nil {
		return nil, fmt.Errorf("fetching Spotify followed artists: %w", err)
	}

	slog.InfoContext(ctx, "Successfully retrieved Spotify followed artists", "href", response.Href, "limit", response.Limit, "offset", response.Offset, "total", response.Total)
	artists := response.Items

	return artists, nil
}

// generateFollowedArtistsCSV encodes artists as CSV.
// It returns an error if the CSV cannot be generated.
func generateFollowedArtistsCSV(ctx context.Context, artists []spotifyFollowingArtist) (string, error) {
	slog.DebugContext(ctx, "Generating CSV from Spotify followed artist data.")

	var csvBuilder strings.Builder
	writer := csv.NewWriter(&csvBuilder)

	if err := writer.Write([]string{
		"Name", "ArtistUrl", "Genres", "Followers", "id",
	}); err != nil {
		return "", fmt.Errorf("writing CSV header: %w", err)
	}

	for _, artist := range artists {
		row := artist.toExportFormat()

		if err := writer.Write([]string{
			row.Name,
			row.ArtistURL,
			row.Genres,
			fmt.Sprintf("%d", row.Followers),
			row.ID,
		}); err != nil {
			return "", fmt.Errorf("writing CSV row: %w", err)
		}
	}

	writer.Flush()
	if err := writer.Error(); err != nil {
		return "", fmt.Errorf("flushing CSV writer: %w", err)
	}

	return csvBuilder.String(), nil
}

// generateFollowedArtistsCosmosDocuments converts artists to [cosmosDocument] values.
// It returns an error if an artist cannot be converted.
func generateFollowedArtistsCosmosDocuments(ctx context.Context, artists []spotifyFollowingArtist) ([]cosmosDocument, error) {
	slog.DebugContext(ctx, "Generating Cosmos documents from Spotify followed artist data.")

	documents := make([]cosmosDocument, 0, len(artists))
	for _, artist := range artists {
		if artist.ID == "" {
			return nil, fmt.Errorf("cannot generate Cosmos document for Spotify artist without an ID")
		}

		body, err := json.Marshal(artist.toExportFormat())
		if err != nil {
			return nil, fmt.Errorf("marshalling Spotify artist %q to JSON: %w", artist.ID, err)
		}

		documents = append(documents, cosmosDocument{ID: artist.ID, Body: body})
	}

	return documents, nil
}

// exportFollowedArtistsToBlob exports artists to Azure Blob Storage as CSV.
// It returns an error if the export fails.
func exportFollowedArtistsToBlob(ctx context.Context, artists []spotifyFollowingArtist) error {
	artistsCSV, err := generateFollowedArtistsCSV(ctx, artists)
	if err != nil {
		return fmt.Errorf("generating CSV from followed artists: %w", err)
	}

	blobName := getSpotifyBlobName(azureExportFollowingName)
	if err := uploadBlobBuffer(ctx, spotifyBlobContainerName, blobName, []byte(artistsCSV)); err != nil {
		return fmt.Errorf("uploading followed artists CSV to Azure Blob Storage: %w", err)
	}

	slog.InfoContext(ctx, "Uploaded followed artists CSV to Azure Blob Storage", "container", spotifyBlobContainerName, "blob", blobName)
	return nil
}

// exportFollowedArtistsToCosmos exports artists to Azure Cosmos DB.
// It returns an error if the export fails.
func exportFollowedArtistsToCosmos(ctx context.Context, artists []spotifyFollowingArtist) error {
	documents, err := generateFollowedArtistsCosmosDocuments(ctx, artists)
	if err != nil {
		return fmt.Errorf("generating Cosmos documents from followed artists: %w", err)
	}

	containerClient, err := newCosmosContainerClient(azureExportFollowingName)
	if err != nil {
		return fmt.Errorf("creating Cosmos container client: %w", err)
	}

	for _, document := range documents {
		if err := uploadCosmosDocument(ctx, containerClient, document.ID, document.Body); err != nil {
			return fmt.Errorf("uploading followed artist to Cosmos: %w", err)
		}
	}

	slog.InfoContext(ctx, "Uploaded followed artists to Cosmos", "container", azureExportFollowingName, "documents", len(documents))
	return nil
}
