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

type SpotifyPlaylist struct {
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

type SpotifyTrackPlaylistMetadata struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Owner struct {
		ID string `json:"id"`
	} `json:"owner"`
	URL struct {
		Spotify string `json:"spotify"`
	} `json:"external_urls"`
}

type SpotifyPlaylistTrack struct {
	Playlist SpotifyTrackPlaylistMetadata `json:"playlist"`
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

type AzureExportPlaylistTrack struct {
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

// Map Spotify API entity to Azure export entity
func (t SpotifyPlaylistTrack) ToExportFormat() AzureExportPlaylistTrack {
	var artistNames, artistURLs []string
	for _, artist := range t.Track.Artists {
		artistNames = append(artistNames, artist.Name)
		artistURLs = append(artistURLs, artist.ExternalURLs.Spotify)
	}

	return AzureExportPlaylistTrack{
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

func PlaylistsSpotifyFetch(ctx context.Context, accessToken string, pagination bool) ([]SpotifyPlaylist, error) {
	var endpoint = "me/playlists"

	slog.InfoContext(ctx, "Fetching Spotify playlists", "url", endpoint)

	response, err := InvokeSpotifyApiRequest[SpotifyPlaylist](ctx, accessToken, "GET", endpoint, nil, nil, pagination)
	if err != nil {
		return nil, fmt.Errorf("fetching Spotify playlists: %w", err)
	}

	slog.InfoContext(ctx, "Successfully retrieved Spotify playlists", "href", response.Href, "limit", response.Limit, "offset", response.Offset, "total", response.Total)
	playlists := response.Items

	return playlists, nil
}

func PlaylistItemsSpotifyFecth(ctx context.Context, accessToken string, playlist SpotifyPlaylist, pagination bool) ([]SpotifyPlaylistTrack, error) {
	var endpoint = fmt.Sprintf("playlists/%s/items", playlist.ID)

	slog.InfoContext(ctx, "Fetching Spotify playlist items", "url", endpoint)

	response, err := InvokeSpotifyApiRequest[SpotifyPlaylistTrack](ctx, accessToken, "GET", endpoint, nil, nil, pagination)
	if err != nil {
		return nil, fmt.Errorf("fetching Spotify playlist items: %w", err)
	}

	slog.InfoContext(ctx, "Successfully retrieved Spotify playlist items", "href", response.Href, "limit", response.Limit, "offset", response.Offset, "total", response.Total)
	tracks := response.Items

	for i := range tracks {
		tracks[i].Playlist = SpotifyTrackPlaylistMetadata{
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

func PlaylistItemsGenerateCsv(ctx context.Context, tracks []SpotifyPlaylistTrack) (string, error) {
	slog.DebugContext(ctx, "Generating CSV from Spotify playlist track data.")

	var csvBuilder strings.Builder
	writer := csv.NewWriter(&csvBuilder)

	if err := writer.Write([]string{
		"PlaylistName", "PlaylistOwner", "PlaylistUrl", "AddedAt", "AddedBy", "Name", "TrackUrl", "Artist", "ArtistUrl", "Album", "AlbumUrl", "id",
	}); err != nil {
		return "", fmt.Errorf("writing CSV header: %w", err)
	}

	for _, track := range tracks {
		row := track.ToExportFormat()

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

func PlaylistItemsGenerateCosmosDocuments(ctx context.Context, tracks []SpotifyPlaylistTrack) ([]CosmosDocument, error) {
	slog.DebugContext(ctx, "Generating Cosmos documents from Spotify playlist track data.")

	documents := make([]CosmosDocument, 0, len(tracks))
	for _, track := range tracks {
		if track.Track.ID == "" {
			return nil, fmt.Errorf("cannot generate Cosmos document for Spotify playlist track without an ID")
		}

		body, err := json.Marshal(track.ToExportFormat())
		if err != nil {
			return nil, fmt.Errorf("marshalling Spotify playlist track %q to JSON: %w", track.Track.ID, err)
		}

		documents = append(documents, CosmosDocument{ID: track.Track.ID, Body: body})
	}

	return documents, nil
}
