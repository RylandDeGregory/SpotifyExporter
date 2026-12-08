package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"strconv"

	"github.com/azure/azure-functions-golang-worker/sdk/bindings"
)

// getEnvBoolValue converts a string environment variable to a boolean value.
// Bicep renders booleans in app settings as "True", so the comparison is case-insensitive.
func getEnvBoolValue(name string) bool {
	enabled, err := strconv.ParseBool(os.Getenv(name))
	return err == nil && enabled
}

// greetUserHandler greets the user with their Spotify profile information.
func greetUserHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	slog.InfoContext(
		ctx,
		"Processing HTTP Trigger for greetUserHandler",
		"path", r.URL.Path,
	)

	accessToken, err := getSpotifyAccessToken(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "Error getting Spotify access token", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("Error getting Spotify access token"))
		return
	}

	profile, err := getSpotifyUserProfile(ctx, accessToken)
	if err != nil {
		slog.ErrorContext(ctx, "Error getting Spotify user profile", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("Error getting Spotify user profile"))
		return
	}

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("Hello, " + profile.DisplayName + "! Your Spotify ID is: " + profile.ID))
}

// getLibraryHandler returns the user's Spotify library tracks.
//
// It supports pagination, CSV or JSON output, and optional export to Azure Blob
// Storage or Azure Cosmos DB.
func getLibraryHandler(w http.ResponseWriter, r *http.Request, az *azureServiceContext) {
	ctx := r.Context()
	slog.InfoContext(
		ctx,
		"Processing HTTP Trigger for getLibraryHandler",
		"path", r.URL.Path,
	)

	pagination := r.URL.Query().Get("paginate") == "true"
	outputFormat := r.URL.Query().Get("format")
	destination := r.URL.Query().Get("destination")
	if outputFormat != "csv" && outputFormat != "json" {
		slog.ErrorContext(ctx, "Unsupported output format", "format", outputFormat)
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte("Unsupported output format. Only 'csv' and 'json' are supported."))
		return
	}

	accessToken, err := getSpotifyAccessToken(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "getting Spotify access token", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("Error getting Spotify access token"))
		return
	}

	tracks, err := fetchLibrary(ctx, accessToken, pagination)
	if err != nil {
		slog.ErrorContext(ctx, "getting Spotify library tracks", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("Error getting Spotify library tracks"))
		return
	}

	output := []byte{}
	switch outputFormat {
	case "csv":
		csv, err := generateLibraryCSV(ctx, tracks)
		if err != nil {
			slog.ErrorContext(ctx, "generating CSV from library tracks", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error generating CSV from library tracks"))
			return
		}
		output = []byte(csv)
	case "json":
		jsonData, err := json.MarshalIndent(tracks, "", "  ")
		if err != nil {
			slog.ErrorContext(ctx, "generating JSON from library tracks", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error generating JSON from library tracks"))
			return
		}
		output = jsonData
	}

	switch destination {
	case "blob":
		if err := exportToBlob(ctx, az, azureExportLibraryName, tracks, generateLibraryCSV); err != nil {
			slog.ErrorContext(ctx, "exporting library to Blob", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error exporting library to Blob"))
			return
		}
	case "cosmos":
		if err := exportToCosmos(ctx, az, azureExportLibraryName, tracks, generateLibraryCosmosDocuments); err != nil {
			slog.ErrorContext(ctx, "exporting library to Cosmos", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error exporting library to Cosmos"))
			return
		}
	}

	w.WriteHeader(http.StatusOK)
	w.Write(output)
}

// getFollowingHandler returns the artists followed by the user.
//
// It supports pagination, CSV or JSON output, and optional export to Azure Blob
// Storage or Azure Cosmos DB.
func getFollowingHandler(w http.ResponseWriter, r *http.Request, az *azureServiceContext) {
	ctx := r.Context()
	slog.InfoContext(
		ctx,
		"Processing HTTP Trigger for getFollowingHandler",
		"path", r.URL.Path,
	)

	pagination := r.URL.Query().Get("paginate") == "true"
	outputFormat := r.URL.Query().Get("format")
	destination := r.URL.Query().Get("destination")
	if outputFormat != "csv" && outputFormat != "json" {
		slog.ErrorContext(ctx, "Unsupported output format", "format", outputFormat)
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte("Unsupported output format. Only 'csv' and 'json' are supported."))
		return
	}

	accessToken, err := getSpotifyAccessToken(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "getting Spotify access token", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("Error getting Spotify access token"))
		return
	}

	tracks, err := fetchFollowedArtists(ctx, accessToken, pagination)
	if err != nil {
		slog.ErrorContext(ctx, "getting Spotify followed artists", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("Error getting Spotify followed artists"))
		return
	}

	output := []byte{}
	switch outputFormat {
	case "csv":
		csv, err := generateFollowedArtistsCSV(ctx, tracks)
		if err != nil {
			slog.ErrorContext(ctx, "generating CSV from followed artists", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error generating CSV from followed artists"))
			return
		}
		output = []byte(csv)
	case "json":
		jsonData, err := json.MarshalIndent(tracks, "", "  ")
		if err != nil {
			slog.ErrorContext(ctx, "generating JSON from followed artists", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error generating JSON from followed artists"))
			return
		}
		output = jsonData
	}

	switch destination {
	case "blob":
		if err := exportToBlob(ctx, az, azureExportFollowingName, tracks, generateFollowedArtistsCSV); err != nil {
			slog.ErrorContext(ctx, "exporting followed artists to blob", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error exporting followed artists to blob"))
			return
		}
	case "cosmos":
		if err := exportToCosmos(ctx, az, azureExportFollowingName, tracks, generateFollowedArtistsCosmosDocuments); err != nil {
			slog.ErrorContext(ctx, "exporting followed artists to Cosmos", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error exporting followed artists to Cosmos"))
			return
		}
	}

	w.WriteHeader(http.StatusOK)
	w.Write(output)
}

// getPlaylistHandler returns the tracks from the user's Spotify playlists.
//
// It supports pagination, CSV or JSON output, and optional export to Azure Blob
// Storage or Azure Cosmos DB.
func getPlaylistHandler(w http.ResponseWriter, r *http.Request, az *azureServiceContext) {
	ctx := r.Context()
	slog.InfoContext(
		ctx,
		"Processing HTTP Trigger for getPlaylistHandler",
		"path", r.URL.Path,
	)

	pagination := r.URL.Query().Get("paginate") == "true"
	outputFormat := r.URL.Query().Get("format")
	destination := r.URL.Query().Get("destination")
	if outputFormat != "csv" && outputFormat != "json" {
		slog.ErrorContext(ctx, "Unsupported output format", "format", outputFormat)
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte("Unsupported output format. Only 'csv' and 'json' are supported."))
		return
	}

	accessToken, err := getSpotifyAccessToken(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "getting Spotify access token", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("Error getting Spotify access token"))
		return
	}

	playlists, err := fetchPlaylists(ctx, accessToken, pagination)
	if err != nil {
		slog.ErrorContext(ctx, "getting Spotify playlists", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("Error getting Spotify playlists"))
		return
	}

	tracks := []spotifyPlaylistTrack{}
	for _, playlist := range playlists {
		trackList, err := fetchPlaylistItems(ctx, accessToken, playlist, pagination)
		if err != nil {
			slog.ErrorContext(ctx, "getting Spotify playlist items", "error", err, "playlist_id", playlist.ID)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error getting Spotify playlist items"))
			return
		}
		tracks = append(tracks, trackList...)
	}

	output := []byte{}
	switch outputFormat {
	case "csv":
		csv, err := generatePlaylistItemsCSV(ctx, tracks)
		if err != nil {
			slog.ErrorContext(ctx, "generating CSV from playlists", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error generating CSV from playlists"))
			return
		}
		output = []byte(csv)
	case "json":
		jsonData, err := json.MarshalIndent(tracks, "", "  ")
		if err != nil {
			slog.ErrorContext(ctx, "generating JSON from playlists", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error generating JSON from playlists"))
			return
		}
		output = jsonData
	}

	switch destination {
	case "blob":
		if err := exportToBlob(ctx, az, azureExportPlaylistName, tracks, generatePlaylistItemsCSV); err != nil {
			slog.ErrorContext(ctx, "exporting playlist tracks to blob", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error exporting playlist tracks to blob"))
			return
		}
	case "cosmos":
		if err := exportToCosmos(ctx, az, azureExportPlaylistName, tracks, generatePlaylistItemsCosmosDocuments); err != nil {
			slog.ErrorContext(ctx, "exporting playlist tracks to cosmos", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error exporting playlist tracks to cosmos"))
			return
		}
	}

	w.WriteHeader(http.StatusOK)
	w.Write(output)
}

// getRecentlyPlayedHandler handles the HTTP request for fetching recently played tracks.
//
// It supports pagination, CSV or JSON output, and optional export to Azure Blob
// Storage or Azure Cosmos DB.
func getRecentlyPlayedHandler(w http.ResponseWriter, r *http.Request, az *azureServiceContext) {
	ctx := r.Context()
	slog.InfoContext(
		ctx,
		"Processing HTTP Trigger for getRecentlyPlayedHandler",
		"path", r.URL.Path,
	)

	pagination := r.URL.Query().Get("paginate") == "true"
	outputFormat := r.URL.Query().Get("format")
	destination := r.URL.Query().Get("destination")
	if outputFormat != "csv" && outputFormat != "json" {
		slog.ErrorContext(ctx, "Unsupported output format", "format", outputFormat)
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte("Unsupported output format. Only 'csv' and 'json' are supported."))
		return
	}

	accessToken, err := getSpotifyAccessToken(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "getting Spotify access token", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("Error getting Spotify access token"))
		return
	}

	tracks, err := fetchRecentlyPlayed(ctx, accessToken, pagination)
	if err != nil {
		slog.ErrorContext(ctx, "fetching recently played tracks", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("Error fetching recently played tracks"))
		return
	}

	output := []byte{}
	switch outputFormat {
	case "csv":
		csv, err := generateRecentlyPlayedCSV(ctx, tracks)
		if err != nil {
			slog.ErrorContext(ctx, "generating CSV from recently played tracks", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error generating CSV from recently played tracks"))
			return
		}
		output = []byte(csv)
	case "json":
		jsonData, err := json.MarshalIndent(tracks, "", "  ")
		if err != nil {
			slog.ErrorContext(ctx, "generating JSON from recently played tracks", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error generating JSON from recently played tracks"))
			return
		}
		output = jsonData
	}

	switch destination {
	case "blob":
		if err := exportToBlob(ctx, az, azureExportRecentlyPlayedName, tracks, generateRecentlyPlayedCSV); err != nil {
			slog.ErrorContext(ctx, "exporting recently played tracks to blob", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error exporting recently played tracks to blob"))
			return
		}
	case "cosmos":
		if err := exportToCosmos(ctx, az, azureExportRecentlyPlayedName, tracks, generateRecentlyPlayedCosmosDocuments); err != nil {
			slog.ErrorContext(ctx, "exporting recently played tracks to Cosmos", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error exporting recently played tracks to Cosmos"))
			return
		}
	}

	w.WriteHeader(http.StatusOK)
	w.Write(output)
}

// spotifyUpdateWeekly handles the weekly update for Spotify data.
//
// It fetches the user's library, followed artists, and playlists, then exports
// the data to Azure Blob Storage or Azure Cosmos DB when configured.
func spotifyUpdateWeekly(ctx context.Context, timer bindings.TimerInfo, az *azureServiceContext) error {
	slog.InfoContext(
		ctx,
		"Processing Timer Trigger for spotifyUpdateWeekly",
		"timer_ran_at", timer.ScheduleStatus.Next,
	)

	blobExportEnabled := getEnvBoolValue("STORAGE_ENABLED")
	cosmosExportEnabled := getEnvBoolValue("COSMOS_ENABLED")

	accessToken, err := getSpotifyAccessToken(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "getting Spotify access token", "error", err)
		return err
	}

	library, err := fetchLibrary(ctx, accessToken, true)
	if err != nil {
		slog.ErrorContext(ctx, "fetching Spotify library", "error", err)
		return err
	}

	if blobExportEnabled {
		if err := exportToBlob(ctx, az, azureExportLibraryName, library, generateLibraryCSV); err != nil {
			slog.ErrorContext(ctx, "exporting library to Blob", "error", err)
			return err
		}
	}

	if cosmosExportEnabled {
		if err := exportToCosmos(ctx, az, azureExportLibraryName, library, generateLibraryCosmosDocuments); err != nil {
			slog.ErrorContext(ctx, "exporting library to Cosmos", "error", err)
			return err
		}
	}

	followedArtists, err := fetchFollowedArtists(ctx, accessToken, true)
	if err != nil {
		slog.ErrorContext(ctx, "fetching followed artists", "error", err)
		return err
	}

	if blobExportEnabled {
		if err := exportToBlob(ctx, az, azureExportFollowingName, followedArtists, generateFollowedArtistsCSV); err != nil {
			slog.ErrorContext(ctx, "exporting followed artists to Blob", "error", err)
			return err
		}
	}

	if cosmosExportEnabled {
		if err := exportToCosmos(ctx, az, azureExportFollowingName, followedArtists, generateFollowedArtistsCosmosDocuments); err != nil {
			slog.ErrorContext(ctx, "exporting followed artists to Cosmos", "error", err)
			return err
		}
	}

	playlists, err := fetchPlaylists(ctx, accessToken, true)
	if err != nil {
		slog.ErrorContext(ctx, "fetching playlists", "error", err)
		return err
	}

	playlistTracks := []spotifyPlaylistTrack{}
	for _, playlist := range playlists {
		trackList, err := fetchPlaylistItems(ctx, accessToken, playlist, true)
		if err != nil {
			slog.ErrorContext(ctx, "getting Spotify playlist items", "error", err, "playlist_id", playlist.ID)
			return err
		}
		playlistTracks = append(playlistTracks, trackList...)
	}

	if blobExportEnabled {
		if err := exportToBlob(ctx, az, azureExportPlaylistName, playlistTracks, generatePlaylistItemsCSV); err != nil {
			slog.ErrorContext(ctx, "exporting playlists to Blob", "error", err)
			return err
		}
	}

	if cosmosExportEnabled {
		if err := exportToCosmos(ctx, az, azureExportPlaylistName, playlistTracks, generatePlaylistItemsCosmosDocuments); err != nil {
			slog.ErrorContext(ctx, "exporting playlists to Cosmos", "error", err)
			return err
		}
	}

	return nil
}

// spotifyUpdateRecentlyPlayedHourly handles the hourly update of recently played tracks from Spotify.
//
// It exports the data to Azure Blob Storage or Azure Cosmos DB when configured.
func spotifyUpdateRecentlyPlayedHourly(ctx context.Context, timer bindings.TimerInfo, az *azureServiceContext) error {
	slog.InfoContext(
		ctx,
		"Processing Timer Trigger for spotifyUpdateRecentlyPlayedHourly",
		"timer_ran_at", timer.ScheduleStatus.Next,
	)

	blobExportEnabled := getEnvBoolValue("STORAGE_ENABLED")
	cosmosExportEnabled := getEnvBoolValue("COSMOS_ENABLED")

	accessToken, err := getSpotifyAccessToken(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "getting Spotify access token", "error", err)
		return err
	}

	recentlyPlayed, err := fetchRecentlyPlayed(ctx, accessToken, false)
	if err != nil {
		slog.ErrorContext(ctx, "fetching recently played tracks", "error", err)
		return err
	}

	if blobExportEnabled {
		if err := exportToBlob(ctx, az, azureExportRecentlyPlayedName, recentlyPlayed, generateRecentlyPlayedCSV); err != nil {
			slog.ErrorContext(ctx, "exporting recently played tracks to Blob", "error", err)
			return err
		}
	}

	if cosmosExportEnabled {
		if err := exportToCosmos(ctx, az, azureExportRecentlyPlayedName, recentlyPlayed, generateRecentlyPlayedCosmosDocuments); err != nil {
			slog.ErrorContext(ctx, "exporting recently played tracks to Cosmos", "error", err)
			return err
		}
	}

	return nil
}
