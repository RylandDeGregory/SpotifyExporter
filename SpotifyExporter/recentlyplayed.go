package main

import (
	"context"
	"crypto/md5"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"strings"
)

// azureExportRecentlyPlayedName is the Azure Storage blob path prefix and Cosmos container name for recently played exports.
const azureExportRecentlyPlayedName = "RecentlyPlayed"

// spotifyRecentlyPlayed represents the Spotify API response for a user's recently played tracks.
type spotifyRecentlyPlayed struct {
	Track struct {
		Name  string `json:"name"`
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
	Context struct {
		ExternalURLs struct {
			Spotify string `json:"spotify"`
		} `json:"external_urls"`
	} `json:"context"`
	PlayedAt string `json:"played_at"`
}

// azureExportRecentlyPlayed represents the format for exporting a [spotifyRecentlyPlayed] track to Azure.
type azureExportRecentlyPlayed struct {
	Album     string `json:"Album"`
	AlbumURL  string `json:"AlbumURL"`
	Artist    string `json:"Artist"`
	ArtistURL string `json:"ArtistURL"`
	Context   string `json:"Context"`
	Name      string `json:"Name"`
	PlayedAt  string `json:"PlayedAt"`
	TrackURL  string `json:"TrackURL"`
	ID        string `json:"id"`
}

// generateTrackHash generates a unique hash for a recently played track.
func generateTrackHash(t spotifyRecentlyPlayed) string {
	h := md5.New()
	s := t.PlayedAt + "_" + t.Track.ID
	io.WriteString(h, s)

	return fmt.Sprintf("%x", h.Sum(nil))
}

// toExportFormat converts a [spotifyRecentlyPlayed] to [azureExportRecentlyPlayed].
func (t spotifyRecentlyPlayed) toExportFormat() azureExportRecentlyPlayed {
	var artistNames, artistURLs []string
	for _, artist := range t.Track.Artists {
		artistNames = append(artistNames, artist.Name)
		artistURLs = append(artistURLs, artist.ExternalURLs.Spotify)
	}

	return azureExportRecentlyPlayed{
		Album:     t.Track.Album.Name,
		AlbumURL:  t.Track.Album.ExternalURLs.Spotify,
		Artist:    strings.Join(artistNames, ", "),
		ArtistURL: strings.Join(artistURLs, ", "),
		Context:   t.Context.ExternalURLs.Spotify,
		PlayedAt:  t.PlayedAt,
		Name:      t.Track.Name,
		TrackURL:  t.Track.ExternalURLs.Spotify,
		ID:        generateTrackHash(t),
	}
}

// fetchRecentlyPlayed fetches the user's recently played tracks from the Spotify API.
// It returns an error if the request fails.
func fetchRecentlyPlayed(ctx context.Context, accessToken string, pagination bool) ([]spotifyRecentlyPlayed, error) {
	const endpoint = "me/player/recently-played"

	slog.InfoContext(ctx, "Fetching recently played tracks", "url", endpoint)

	query := url.Values{}
	query.Set("limit", "50") // The API returns at max 50 recently played tracks per request

	response, err := invokeSpotifyAPIRequest[spotifyRecentlyPlayed](ctx, accessToken, "GET", endpoint, nil, query, pagination)
	if err != nil {
		return nil, fmt.Errorf("fetching recently played tracks: %w", err)
	}

	slog.InfoContext(ctx, "Successfully retrieved recently played tracks", "href", response.Href, "limit", response.Limit, "offset", response.Offset, "total", response.Total)
	return response.Items, nil
}

// generateRecentlyPlayedCSV encodes tracks as CSV.
// It returns an error if the CSV cannot be generated.
func generateRecentlyPlayedCSV(ctx context.Context, tracks []spotifyRecentlyPlayed) (string, error) {
	slog.DebugContext(ctx, "Generating CSV for recently played tracks")

	var csvBuilder strings.Builder
	writer := csv.NewWriter(&csvBuilder)

	// Write CSV header
	if err := writer.Write([]string{
		"Album", "AlbumURL", "Artist", "ArtistURL", "Context", "Name", "PlayedAt", "TrackURL", "id",
	}); err != nil {
		return "", fmt.Errorf("writing CSV header: %w", err)
	}

	// Write CSV rows
	for _, track := range tracks {
		row := track.toExportFormat()

		if err := writer.Write([]string{
			row.Album,
			row.AlbumURL,
			row.Artist,
			row.ArtistURL,
			row.Context,
			row.Name,
			row.PlayedAt,
			row.TrackURL,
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

// generateRecentlyPlayedCosmosDocuments generates Cosmos DB documents from recently played tracks.
// It skips tracks without a Spotify ID and returns an error if a track cannot be converted.
func generateRecentlyPlayedCosmosDocuments(ctx context.Context, tracks []spotifyRecentlyPlayed) ([]cosmosDocument, error) {
	slog.DebugContext(ctx, "Generating Cosmos DB documents for recently played tracks")

	documents := make([]cosmosDocument, 0, len(tracks))
	for _, track := range tracks {
		// Local files and unavailable tracks have no Spotify ID, so they cannot be stored.
		if track.Track.ID == "" {
			slog.WarnContext(ctx, "Skipping recently played track without a Spotify ID for Cosmos export", "track", track.Track.Name)
			continue
		}

		export := track.toExportFormat()
		body, err := json.Marshal(export)
		if err != nil {
			return nil, fmt.Errorf("marshaling Spotify recently played track %q to JSON: %w", track.Track.ID, err)
		}

		documents = append(documents, cosmosDocument{ID: export.ID, Body: body})
	}

	return documents, nil
}

// exportRecentlyPlayedToBlob exports tracks to Azure Blob Storage as CSV.
// It returns an error if the export fails.
func exportRecentlyPlayedToBlob(ctx context.Context, tracks []spotifyRecentlyPlayed) error {
	recentlyPlayedCSV, err := generateRecentlyPlayedCSV(ctx, tracks)
	if err != nil {
		return fmt.Errorf("generating CSV from recently played tracks: %w", err)
	}

	blobName := getSpotifyBlobName(azureExportRecentlyPlayedName)
	if err := uploadBlobBuffer(ctx, spotifyBlobContainerName, blobName, []byte(recentlyPlayedCSV)); err != nil {
		return fmt.Errorf("uploading recently played CSV to blob: %w", err)
	}

	slog.InfoContext(ctx, "Uploaded recently played tracks CSV to Azure Blob Storage", "container", spotifyBlobContainerName, "blob", blobName)
	return nil
}

// exportRecentlyPlayedToCosmos exports tracks to Cosmos DB.
// It returns an error if the export fails.
func exportRecentlyPlayedToCosmos(ctx context.Context, tracks []spotifyRecentlyPlayed) error {
	documents, err := generateRecentlyPlayedCosmosDocuments(ctx, tracks)
	if err != nil {
		return fmt.Errorf("generating Cosmos DB documents from recently played tracks: %w", err)
	}

	containerClient, err := newCosmosContainerClient(azureExportRecentlyPlayedName)
	if err != nil {
		return fmt.Errorf("creating Cosmos container client: %w", err)
	}

	for _, document := range documents {
		if err := uploadCosmosDocument(ctx, containerClient, document.ID, document.Body); err != nil {
			return fmt.Errorf("uploading recently played track to Cosmos DB: %w", err)
		}
	}

	slog.InfoContext(ctx, "Uploaded recently played tracks to Cosmos DB", "count", len(documents))
	return nil
}
