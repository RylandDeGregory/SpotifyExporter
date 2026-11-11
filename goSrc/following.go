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

type SpotifyFollowingArtist struct {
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

type AzureExportFollowingArtist struct {
	Name      string `json:"Name"`
	ArtistURL string `json:"ArtistURL"`
	Genres    string `json:"Genres"`
	Followers int    `json:"Followers"`
	ID        string `json:"id"`
}

// Map Spotify API entity to Azure export entity
func (a SpotifyFollowingArtist) ToExportFormat() AzureExportFollowingArtist {
	return AzureExportFollowingArtist{
		Name:      a.Name,
		ArtistURL: a.ExternalURLs.Spotify,
		Genres:    strings.Join(a.Genres, ", "),
		Followers: a.Followers.Total,
		ID:        a.ID,
	}
}

func FollowedArtistsSpotifyFetch(ctx context.Context, accessToken string, pagination bool) ([]SpotifyFollowingArtist, error) {
	var endpoint = "me/following"
	query := url.Values{}
	query.Set("type", "artist")

	slog.InfoContext(ctx, "Fetching Spotify followed artists", "url", endpoint)

	response, err := InvokeSpotifyApiRequest[SpotifyFollowingArtist](ctx, accessToken, "GET", endpoint, nil, query, pagination)
	if err != nil {
		return nil, fmt.Errorf("fetching Spotify followed artists: %w", err)
	}

	slog.InfoContext(ctx, "Successfully retrieved Spotify followed artists", "href", response.Href, "limit", response.Limit, "offset", response.Offset, "total", response.Total)
	artists := response.Items

	return artists, nil
}

func FollowedArtistsGenerateCsv(ctx context.Context, artists []SpotifyFollowingArtist) (string, error) {
	slog.DebugContext(ctx, "Generating CSV from Spotify followed artist data.")

	var csvBuilder strings.Builder
	writer := csv.NewWriter(&csvBuilder)

	if err := writer.Write([]string{
		"Name", "ArtistUrl", "Genres", "Followers", "id",
	}); err != nil {
		return "", fmt.Errorf("writing CSV header: %w", err)
	}

	for _, artist := range artists {
		row := artist.ToExportFormat()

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

func FollowedArtistsGenerateCosmosDocuments(ctx context.Context, artists []SpotifyFollowingArtist) ([]CosmosDocument, error) {
	slog.DebugContext(ctx, "Generating Cosmos documents from Spotify followed artist data.")

	documents := make([]CosmosDocument, 0, len(artists))
	for _, artist := range artists {
		if artist.ID == "" {
			return nil, fmt.Errorf("cannot generate Cosmos document for Spotify artist without an ID")
		}

		body, err := json.Marshal(artist.ToExportFormat())
		if err != nil {
			return nil, fmt.Errorf("marshalling Spotify artist %q to JSON: %w", artist.ID, err)
		}

		documents = append(documents, CosmosDocument{ID: artist.ID, Body: body})
	}

	return documents, nil
}
