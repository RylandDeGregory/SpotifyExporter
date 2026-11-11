package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/azure/azure-functions-golang-worker/sdk/bindings"
)

func GreetUserHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	slog.InfoContext(
		ctx,
		"Processing HTTP Trigger",
		"path", r.URL.Path,
	)

	accessToken, err := GetSpotifyAccessToken(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "Error getting Spotify access token", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("Error getting Spotify access token"))
		return
	}

	profile, err := GetSpotifyUserProfile(ctx, accessToken)
	if err != nil {
		slog.ErrorContext(ctx, "Error getting Spotify user profile", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("Error getting Spotify user profile"))
		return
	}

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("Hello, " + profile.DisplayName + "! Your Spotify ID is: " + profile.ID))
}

func GetLibraryHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	slog.InfoContext(
		ctx,
		"Processing HTTP Trigger for GetLibraryHandler",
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

	accessToken, err := GetSpotifyAccessToken(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "getting Spotify access token", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("Error getting Spotify access token"))
		return
	}

	tracks, err := LibrarySpotifyFetch(ctx, accessToken, pagination)
	if err != nil {
		slog.ErrorContext(ctx, "getting Spotify library tracks", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("Error getting Spotify library tracks"))
		return
	}

	output := []byte{}
	switch outputFormat {
	case "csv":
		csv, err := LibraryGenerateCsv(ctx, tracks)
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
		serviceClient, err := GetAzureBlobServiceClient()
		if err != nil {
			slog.ErrorContext(ctx, "creating Azure Blob service client", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error creating Azure Blob service client"))
			return
		}

		containerName := "spotify"
		blobName := "Library/" + time.Now().Format(time.RFC3339) + ".csv"
		err = UploadBlobBuffer(ctx, serviceClient, containerName, blobName, output)
		if err != nil {
			slog.ErrorContext(ctx, "uploading library tracks CSV to Azure Blob Storage", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error uploading library tracks CSV to Azure Blob Storage"))
			return
		}

		slog.InfoContext(ctx, "Uploaded library tracks CSV to Azure Blob Storage", "container", containerName, "blob", blobName)
	case "cosmos":
		containerClient, err := GetCosmosContainerClient("Library")
		if err != nil {
			slog.ErrorContext(ctx, "creating Cosmos container client", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error creating Cosmos container client"))
			return
		}

		documents, err := LibraryGenerateCosmosDocuments(ctx, tracks)
		if err != nil {
			slog.ErrorContext(ctx, "generating Cosmos documents from library tracks", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error generating Cosmos documents from library tracks"))
			return
		}

		for _, document := range documents {
			if err := UploadCosmosDocument(ctx, containerClient, document.ID, document.Body); err != nil {
				slog.ErrorContext(ctx, "uploading library tracks to Cosmos", "error", err)
				w.WriteHeader(http.StatusInternalServerError)
				w.Write([]byte("Error uploading library tracks to Cosmos"))
				return
			}
		}

		slog.InfoContext(ctx, "Uploaded library tracks to Cosmos", "container", "Library", "documents", len(documents))
	}

	w.WriteHeader(http.StatusOK)
	w.Write(output)
}

func GetFollowingHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	slog.InfoContext(
		ctx,
		"Processing HTTP Trigger for GetFollowingHandler",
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

	accessToken, err := GetSpotifyAccessToken(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "getting Spotify access token", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("Error getting Spotify access token"))
		return
	}

	tracks, err := FollowedArtistsSpotifyFetch(ctx, accessToken, pagination)
	if err != nil {
		slog.ErrorContext(ctx, "getting Spotify followed artists", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("Error getting Spotify followed artists"))
		return
	}

	output := []byte{}
	switch outputFormat {
	case "csv":
		csv, err := FollowedArtistsGenerateCsv(ctx, tracks)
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
		serviceClient, err := GetAzureBlobServiceClient()
		if err != nil {
			slog.ErrorContext(ctx, "creating Azure Blob service client", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error creating Azure Blob service client"))
			return
		}

		containerName := "spotify"
		blobName := "Following/" + time.Now().Format(time.RFC3339) + ".csv"
		err = UploadBlobBuffer(ctx, serviceClient, containerName, blobName, output)
		if err != nil {
			slog.ErrorContext(ctx, "uploading followed artists CSV to Azure Blob Storage", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error uploading followed artists CSV to Azure Blob Storage"))
			return
		}

		slog.InfoContext(ctx, "Uploaded followed artists CSV to Azure Blob Storage", "container", containerName, "blob", blobName)
	case "cosmos":
		containerClient, err := GetCosmosContainerClient("Following")
		if err != nil {
			slog.ErrorContext(ctx, "creating Cosmos container client", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error creating Cosmos container client"))
			return
		}

		documents, err := FollowedArtistsGenerateCosmosDocuments(ctx, tracks)
		if err != nil {
			slog.ErrorContext(ctx, "generating Cosmos documents from followed artists", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error generating Cosmos documents from followed artists"))
			return
		}

		for _, document := range documents {
			if err := UploadCosmosDocument(ctx, containerClient, document.ID, document.Body); err != nil {
				slog.ErrorContext(ctx, "uploading followed artists to Cosmos", "error", err)
				w.WriteHeader(http.StatusInternalServerError)
				w.Write([]byte("Error uploading followed artists to Cosmos"))
				return
			}
		}

		slog.InfoContext(ctx, "Uploaded followed artists to Cosmos", "container", "Following", "documents", len(documents))
	}

	w.WriteHeader(http.StatusOK)
	w.Write(output)
}

func GetPlaylistsHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	slog.InfoContext(
		ctx,
		"Processing HTTP Trigger for GetPlaylistsHandler",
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

	accessToken, err := GetSpotifyAccessToken(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "getting Spotify access token", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("Error getting Spotify access token"))
		return
	}

	playlists, err := PlaylistsSpotifyFetch(ctx, accessToken, pagination)
	if err != nil {
		slog.ErrorContext(ctx, "getting Spotify playlists", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("Error getting Spotify playlists"))
		return
	}

	tracks := []SpotifyPlaylistTrack{}
	for _, playlist := range playlists {
		trackList, err := PlaylistItemsSpotifyFecth(ctx, accessToken, playlist, pagination)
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
		csv, err := PlaylistItemsGenerateCsv(ctx, tracks)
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
		serviceClient, err := GetAzureBlobServiceClient()
		if err != nil {
			slog.ErrorContext(ctx, "creating Azure Blob service client", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error creating Azure Blob service client"))
			return
		}

		containerName := "spotify"
		blobName := "Playlists/" + time.Now().Format(time.RFC3339) + "." + outputFormat
		err = UploadBlobBuffer(ctx, serviceClient, containerName, blobName, output)
		if err != nil {
			slog.ErrorContext(ctx, "uploading playlist tracks CSV to Azure Blob Storage", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error uploading playlist tracks CSV to Azure Blob Storage"))
			return
		}

		slog.InfoContext(ctx, "Uploaded playlist tracks CSV to Azure Blob Storage", "container", containerName, "blob", blobName)
	case "cosmos":
		containerClient, err := GetCosmosContainerClient("Playlist")
		if err != nil {
			slog.ErrorContext(ctx, "creating Cosmos container client", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error creating Cosmos container client"))
			return
		}

		documents, err := PlaylistItemsGenerateCosmosDocuments(ctx, tracks)
		if err != nil {
			slog.ErrorContext(ctx, "generating Cosmos documents from playlist tracks", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("Error generating Cosmos documents from playlist tracks"))
			return
		}

		for _, document := range documents {
			if err := UploadCosmosDocument(ctx, containerClient, document.ID, document.Body); err != nil {
				slog.ErrorContext(ctx, "uploading playlist tracks to Cosmos", "error", err)
				w.WriteHeader(http.StatusInternalServerError)
				w.Write([]byte("Error uploading playlist tracks to Cosmos"))
				return
			}
		}

		slog.InfoContext(ctx, "Uploaded playlist tracks to Cosmos", "container", "Playlist", "documents", len(documents))
	}

	w.WriteHeader(http.StatusOK)
	w.Write(output)
}

func SpotifyUpdateWeekly(ctx context.Context, timer bindings.TimerInfo) error {
	slog.InfoContext(
		ctx,
		"Processing Timer Trigger for SpotifyUpdateWeekly",
		"timer_ran_at", timer.ScheduleStatus.Next,
	)

	accessToken, err := GetSpotifyAccessToken(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "getting Spotify access token", "error", err)
		return err
	}

	profile, err := GetSpotifyUserProfile(ctx, accessToken)
	if err != nil {
		slog.ErrorContext(ctx, "getting Spotify user profile", "error", err)
		return err
	}

	slog.InfoContext(ctx, "Retrieved Spotify user profile", "display_name", profile.DisplayName, "spotify_id", profile.ID)

	return nil
}
