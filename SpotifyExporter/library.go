package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
)

// azureExportLibraryName is the Azure Storage blob path prefix and Cosmos container name for library exports.
const azureExportLibraryName = "Library"

// spotifyLibraryTrack represents the Spotify API response for a track in the user's Spotify library.
type spotifyLibraryTrack struct {
	AddedAt string `json:"added_at"`
	Track   struct {
		Name  string `json:"name"`
		URI   string `json:"uri"`
		ID    string `json:"id"`
		Album struct {
			Name         string `json:"name"`
			ExternalURLs struct {
				Spotify string `json:"spotify"`
			} `json:"external_urls"`
		} `json:"album"`
		Artists []struct {
			Name         string `json:"name"`
			ExternalURLs struct {
				Spotify string `json:"spotify"`
			} `json:"external_urls"`
		} `json:"artists"`
		ExternalURLs struct {
			Spotify string `json:"spotify"`
		} `json:"external_urls"`
	} `json:"track"`
}

// azureExportLibraryTrack represents the format for exporting a [spotifyLibraryTrack] to Azure.
type azureExportLibraryTrack struct {
	AddedAt   string `json:"AddedAt"`
	Name      string `json:"Name"`
	TrackURL  string `json:"TrackURL"`
	Artist    string `json:"Artist"`
	ArtistURL string `json:"ArtistURL"`
	Album     string `json:"Album"`
	AlbumURL  string `json:"AlbumURL"`
	ID        string `json:"id"`
}

// toExportFormat converts a [spotifyLibraryTrack] to [azureExportLibraryTrack].
func (t spotifyLibraryTrack) toExportFormat() azureExportLibraryTrack {
	var artistNames, artistURLs []string
	for _, artist := range t.Track.Artists {
		artistNames = append(artistNames, artist.Name)
		artistURLs = append(artistURLs, artist.ExternalURLs.Spotify)
	}

	return azureExportLibraryTrack{
		AddedAt:   t.AddedAt,
		Name:      t.Track.Name,
		TrackURL:  t.Track.ExternalURLs.Spotify,
		Artist:    strings.Join(artistNames, ", "),
		ArtistURL: strings.Join(artistURLs, ", "),
		Album:     t.Track.Album.Name,
		AlbumURL:  t.Track.Album.ExternalURLs.Spotify,
		ID:        t.Track.ID,
	}
}

// fetchLibrary fetches the user's Spotify library tracks using accessToken.
// It returns an error if the request fails.
func fetchLibrary(ctx context.Context, accessToken string, pagination bool) ([]spotifyLibraryTrack, error) {
	const endpoint = "me/tracks"

	slog.InfoContext(ctx, "Fetching Spotify library tracks", "url", endpoint)

	response, err := invokeSpotifyAPIRequest[spotifyLibraryTrack](ctx, accessToken, "GET", endpoint, nil, nil, pagination)
	if err != nil {
		return nil, fmt.Errorf("fetching Spotify library tracks: %w", err)
	}

	slog.InfoContext(ctx, "Successfully retrieved Spotify library tracks", "href", response.Href, "limit", response.Limit, "offset", response.Offset, "total", response.Total)
	tracks := response.Items

	return tracks, nil
}

// generateLibraryCSV encodes tracks as CSV.
// It returns an error if the CSV cannot be generated.
func generateLibraryCSV(ctx context.Context, tracks []spotifyLibraryTrack) (string, error) {
	slog.DebugContext(ctx, "Generating CSV from Spotify track data.")

	var csvBuilder strings.Builder
	writer := csv.NewWriter(&csvBuilder)

	if err := writer.Write([]string{
		"AddedAt", "Name", "TrackUrl", "Artist", "ArtistUrl", "Album", "AlbumUrl", "id",
	}); err != nil {
		return "", fmt.Errorf("writing CSV header: %w", err)
	}

	for _, track := range tracks {
		row := track.toExportFormat()

		if err := writer.Write([]string{
			row.AddedAt,
			row.Name,
			row.TrackURL,
			row.Artist,
			row.ArtistURL,
			row.Album,
			row.AlbumURL,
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

// generateLibraryCosmosDocuments converts tracks to [cosmosDocument] values.
// It skips tracks without a Spotify ID and returns an error if a track cannot be converted.
func generateLibraryCosmosDocuments(ctx context.Context, tracks []spotifyLibraryTrack) ([]cosmosDocument, error) {
	slog.DebugContext(ctx, "Generating Cosmos documents from Spotify track data.")

	documents := make([]cosmosDocument, 0, len(tracks))
	for _, track := range tracks {
		// Local files and unavailable tracks have no Spotify ID, so they cannot be stored.
		if track.Track.ID == "" {
			slog.WarnContext(ctx, "Skipping library track without a Spotify ID for Cosmos export", "track", track.Track.Name, "uri", track.Track.URI)
			continue
		}

		body, err := json.Marshal(track.toExportFormat())
		if err != nil {
			return nil, fmt.Errorf("marshalling Spotify library track %q to JSON: %w", track.Track.ID, err)
		}

		documents = append(documents, cosmosDocument{ID: track.Track.ID, Body: body})
	}

	return documents, nil
}

// exportLibraryToBlob exports tracks to Azure Blob Storage as CSV.
// It returns an error if the export fails.
func exportLibraryToBlob(ctx context.Context, tracks []spotifyLibraryTrack) error {
	libraryCSV, err := generateLibraryCSV(ctx, tracks)
	if err != nil {
		return fmt.Errorf("generating CSV from library: %w", err)
	}

	blobName := getSpotifyBlobName(azureExportLibraryName)
	if err := uploadBlobBuffer(ctx, spotifyBlobContainerName, blobName, []byte(libraryCSV)); err != nil {
		return fmt.Errorf("uploading library tracks CSV to Azure Blob Storage: %w", err)
	}

	slog.InfoContext(ctx, "Uploaded library tracks CSV to Azure Blob Storage", "container", spotifyBlobContainerName, "blob", blobName)
	return nil
}

// exportLibraryToCosmos exports tracks to Azure Cosmos DB.
// It returns an error if the export fails.
func exportLibraryToCosmos(ctx context.Context, tracks []spotifyLibraryTrack) error {
	documents, err := generateLibraryCosmosDocuments(ctx, tracks)
	if err != nil {
		return fmt.Errorf("generating Cosmos documents from library: %w", err)
	}

	containerClient, err := newCosmosContainerClient(azureExportLibraryName)
	if err != nil {
		return fmt.Errorf("creating Cosmos container client: %w", err)
	}

	for _, document := range documents {
		if err := uploadCosmosDocument(ctx, containerClient, document.ID, document.Body); err != nil {
			return fmt.Errorf("uploading library track to Cosmos: %w", err)
		}
	}

	slog.InfoContext(ctx, "Uploaded library tracks to Cosmos", "container", azureExportLibraryName, "documents", len(documents))
	return nil
}
