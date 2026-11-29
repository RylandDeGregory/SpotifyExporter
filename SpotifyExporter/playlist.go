package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
)

// azureExportPlaylistName is the Azure Storage blob path prefix and Cosmos container name for playlist exports.
const azureExportPlaylistName = "Playlist"

// spotifyPlaylist represents the Spotify API response for a user's playlist.
type spotifyPlaylist struct {
	Name         string `json:"name"`
	ExternalURLs struct {
		Spotify string `json:"spotify"`
	} `json:"external_urls"`
	ID            string `json:"id"`
	Collaborative bool   `json:"collaborative"`
	Description   string `json:"description"`
	Owner         struct {
		DisplayName string `json:"display_name"`
		ID          string `json:"id"`
	} `json:"owner"`
	Public     bool   `json:"public"`
	SnapshotID string `json:"snapshot_id"`
	Tracks     struct {
		Href  string `json:"href"`
		Total int    `json:"total"`
	} `json:"tracks"`
	Type string `json:"type"`
	URI  string `json:"uri"`
}

// spotifyPlaylistTrack represents a track from a [spotifyPlaylist].
type spotifyPlaylistTrack struct {
	Playlist spotifyTrackPlaylistMetadata `json:"playlist"`
	AddedAt  string                       `json:"added_at"`
	AddedBy  struct {
		ID string `json:"id"`
	} `json:"added_by"`
	Track struct {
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

// spotifyTrackPlaylistMetadata identifies the playlist associated with a [spotifyPlaylistTrack].
type spotifyTrackPlaylistMetadata struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Owner struct {
		ID string `json:"id"`
	} `json:"owner"`
	URL struct {
		Spotify string `json:"spotify"`
	} `json:"external_urls"`
}

// azureExportPlaylistTrack represents the format for exporting a [spotifyPlaylistTrack] to Azure.
type azureExportPlaylistTrack struct {
	PlaylistName  string `json:"PlaylistName"`
	PlaylistOwner string `json:"PlaylistOwner"`
	PlaylistURL   string `json:"PlaylistURL"`
	AddedAt       string `json:"AddedAt"`
	AddedBy       string `json:"AddedBy"`
	Name          string `json:"Name"`
	TrackURL      string `json:"TrackURL"`
	Artist        string `json:"Artist"`
	ArtistURL     string `json:"ArtistURL"`
	Album         string `json:"Album"`
	AlbumURL      string `json:"AlbumURL"`
	ID            string `json:"id"`
}

// toExportFormat converts a [spotifyPlaylistTrack] to [azureExportPlaylistTrack].
func (t spotifyPlaylistTrack) toExportFormat() azureExportPlaylistTrack {
	var artistNames, artistURLs []string
	for _, artist := range t.Track.Artists {
		artistNames = append(artistNames, artist.Name)
		artistURLs = append(artistURLs, artist.ExternalURLs.Spotify)
	}

	return azureExportPlaylistTrack{
		PlaylistName:  t.Playlist.Name,
		PlaylistOwner: t.Playlist.Owner.ID,
		PlaylistURL:   t.Playlist.URL.Spotify,
		AddedAt:       t.AddedAt,
		AddedBy:       t.AddedBy.ID,
		Name:          t.Track.Name,
		TrackURL:      t.Track.ExternalURLs.Spotify,
		Artist:        strings.Join(artistNames, ", "),
		ArtistURL:     strings.Join(artistURLs, ", "),
		Album:         t.Track.Album.Name,
		AlbumURL:      t.Track.Album.ExternalURLs.Spotify,
		ID:            fmt.Sprintf("%s_%s", t.Playlist.ID, t.Track.ID),
	}
}

// fetchPlaylists fetches the user's Spotify playlists using accessToken.
// It returns an error if the request fails.
func fetchPlaylists(ctx context.Context, accessToken string, pagination bool) ([]spotifyPlaylist, error) {
	const endpoint = "me/playlists"

	slog.InfoContext(ctx, "Fetching Spotify playlists", "url", endpoint)

	response, err := invokeSpotifyAPIRequest[spotifyPlaylist](ctx, accessToken, "GET", endpoint, nil, nil, pagination)
	if err != nil {
		return nil, fmt.Errorf("fetching Spotify playlists: %w", err)
	}

	slog.InfoContext(ctx, "Successfully retrieved Spotify playlists", "href", response.Href, "limit", response.Limit, "offset", response.Offset, "total", response.Total)
	playlists := response.Items

	return playlists, nil
}

// fetchPlaylistItems fetches the tracks in playlist using accessToken.
// It returns an error if the request fails.
func fetchPlaylistItems(ctx context.Context, accessToken string, playlist spotifyPlaylist, pagination bool) ([]spotifyPlaylistTrack, error) {
	endpoint := fmt.Sprintf("playlists/%s/items", playlist.ID)

	slog.InfoContext(ctx, "Fetching Spotify playlist items", "url", endpoint)

	response, err := invokeSpotifyAPIRequest[spotifyPlaylistTrack](ctx, accessToken, "GET", endpoint, nil, nil, pagination)
	if err != nil {
		return nil, fmt.Errorf("fetching Spotify playlist items: %w", err)
	}

	slog.InfoContext(ctx, "Successfully retrieved Spotify playlist items", "href", response.Href, "limit", response.Limit, "offset", response.Offset, "total", response.Total)
	tracks := response.Items

	for i := range tracks {
		tracks[i].Playlist = spotifyTrackPlaylistMetadata{
			ID:   playlist.ID,
			Name: playlist.Name,
			Owner: struct {
				ID string `json:"id"`
			}{ID: playlist.Owner.ID},
			URL: struct {
				Spotify string `json:"spotify"`
			}{Spotify: playlist.ExternalURLs.Spotify},
		}
	}
	return tracks, nil
}

// generatePlaylistItemsCSV encodes tracks as CSV.
// It returns an error if the CSV cannot be generated.
func generatePlaylistItemsCSV(ctx context.Context, tracks []spotifyPlaylistTrack) (string, error) {
	slog.DebugContext(ctx, "Generating CSV from Spotify playlist track data.")

	var csvBuilder strings.Builder
	writer := csv.NewWriter(&csvBuilder)

	if err := writer.Write([]string{
		"PlaylistName", "PlaylistOwner", "PlaylistUrl", "AddedAt", "AddedBy", "Name", "TrackUrl", "Artist", "ArtistUrl", "Album", "AlbumUrl", "id",
	}); err != nil {
		return "", fmt.Errorf("writing CSV header: %w", err)
	}

	for _, track := range tracks {
		row := track.toExportFormat()

		if err := writer.Write([]string{
			regexp.MustCompile(`[^a-zA-Z0-9 -]`).ReplaceAllString(row.PlaylistName, ""),
			row.PlaylistOwner,
			row.PlaylistURL,
			row.AddedAt,
			row.AddedBy,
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

// generatePlaylistItemsCosmosDocuments converts tracks to [cosmosDocument] values.
// It returns an error if a track cannot be converted.
func generatePlaylistItemsCosmosDocuments(ctx context.Context, tracks []spotifyPlaylistTrack) ([]cosmosDocument, error) {
	slog.DebugContext(ctx, "Generating Cosmos documents from Spotify playlist track data.")

	documents := make([]cosmosDocument, 0, len(tracks))
	for _, track := range tracks {
		// Local files and unavailable tracks have no Spotify ID, so they cannot be stored.
		if track.Track.ID == "" {
			slog.WarnContext(ctx, "Skipping playlist track without a Spotify ID for Cosmos export", "playlist", track.Playlist.Name, "track", track.Track.Name, "uri", track.Track.URI)
			continue
		}

		export := track.toExportFormat()
		body, err := json.Marshal(export)
		if err != nil {
			return nil, fmt.Errorf("marshalling Spotify playlist track %q to JSON: %w", track.Track.ID, err)
		}

		documents = append(documents, cosmosDocument{ID: export.ID, Body: body})
	}

	return documents, nil
}

// exportPlaylistItemsToBlob exports tracks to Azure Blob Storage as CSV.
// It returns an error if the export fails.
func exportPlaylistItemsToBlob(ctx context.Context, tracks []spotifyPlaylistTrack) error {
	tracksCSV, err := generatePlaylistItemsCSV(ctx, tracks)
	if err != nil {
		return fmt.Errorf("generating CSV from playlist tracks: %w", err)
	}

	blobName := getSpotifyBlobName(azureExportPlaylistName)
	if err := uploadBlobBuffer(ctx, spotifyBlobContainerName, blobName, []byte(tracksCSV)); err != nil {
		return fmt.Errorf("uploading playlist tracks CSV to Azure Blob Storage: %w", err)
	}

	slog.InfoContext(ctx, "Uploaded playlist tracks CSV to Azure Blob Storage", "container", spotifyBlobContainerName, "blob", blobName)
	return nil
}

// exportPlaylistItemsToCosmos exports tracks to Azure Cosmos DB.
// It returns an error if the export fails.
func exportPlaylistItemsToCosmos(ctx context.Context, tracks []spotifyPlaylistTrack) error {
	documents, err := generatePlaylistItemsCosmosDocuments(ctx, tracks)
	if err != nil {
		return fmt.Errorf("generating Cosmos documents from playlist tracks: %w", err)
	}

	containerClient, err := newCosmosContainerClient(azureExportPlaylistName)
	if err != nil {
		return fmt.Errorf("creating Cosmos container client: %w", err)
	}

	for _, document := range documents {
		if err := uploadCosmosDocument(ctx, containerClient, document.ID, document.Body); err != nil {
			return fmt.Errorf("uploading playlist track to Cosmos: %w", err)
		}
	}

	slog.InfoContext(ctx, "Uploaded playlist tracks to Cosmos", "container", azureExportPlaylistName, "documents", len(documents))
	return nil
}
