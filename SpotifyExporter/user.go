package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
)

// spotifyUserProfile represents the current user's Spotify profile.
type spotifyUserProfile struct {
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
	ID          string `json:"id"`
	URI         string `json:"uri"`
	Country     string `json:"country"`
}

// getSpotifyUserProfile retrieves the current user's profile using accessToken.
// It returns an error if the request fails or Spotify responds with a
// non-success status code.
func getSpotifyUserProfile(ctx context.Context, accessToken string) (spotifyUserProfile, error) {
	// Create the request.
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		spotifyAPIBaseURL+"/me",
		nil,
	)
	if err != nil {
		return spotifyUserProfile{}, fmt.Errorf("creating user profile request: %w", err)
	}
	// Set the request headers.
	request.Header.Set("Authorization", "Bearer "+accessToken)

	// Execute the request.
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return spotifyUserProfile{}, fmt.Errorf("executing user profile request: %w", err)
	}

	// Ensure the response body is closed after reading.
	defer response.Body.Close()

	// Check for a non-OK status code.
	if response.StatusCode != http.StatusOK {
		var spotErr spotifyError
		err := json.NewDecoder(response.Body).Decode(&spotErr)
		if err != nil {
			return spotifyUserProfile{}, fmt.Errorf("getting user profile, status code: %d: %w", response.StatusCode, err)
		}
		if spotErr.Error != "" {
			return spotifyUserProfile{}, fmt.Errorf("getting user profile, status code: %d, error: %s, description: %s", response.StatusCode, spotErr.Error, spotErr.ErrorDescription)
		}
		return spotifyUserProfile{}, fmt.Errorf("getting user profile, status code: %d", response.StatusCode)
	}

	slog.InfoContext(ctx, "Successfully retrieved Spotify user profile", "status_code", response.StatusCode)

	// Decode the response body.
	var profile spotifyUserProfile
	err = json.NewDecoder(response.Body).Decode(&profile)
	if err != nil {
		return spotifyUserProfile{}, fmt.Errorf("decoding response body: %w", err)
	}

	slog.InfoContext(ctx, "Successfully decoded Spotify user profile", "display_name", profile.DisplayName)

	return profile, nil
}
