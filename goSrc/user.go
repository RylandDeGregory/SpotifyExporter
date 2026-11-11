package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
)

type SpotifyUserProfile struct {
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
	ID          string `json:"id"`
	URI         string `json:"uri"`
	Country     string `json:"country"`
}

func GetSpotifyUserProfile(ctx context.Context, accessToken string) (SpotifyUserProfile, error) {
	// Create request
	request, err := http.NewRequest(
		http.MethodGet,
		spotifyAPIBaseURL+"/me",
		nil,
	)
	if err != nil {
		return SpotifyUserProfile{}, fmt.Errorf("creating user profile request: %v", err)
	}
	// Set request headers
	request.Header.Set("Authorization", "Bearer "+accessToken)

	// Execute request
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return SpotifyUserProfile{}, fmt.Errorf("executing user profile request: %v", err)
	}

	// Ensure the response body is closed after reading
	defer response.Body.Close()

	// Check for non-200 status code
	if response.StatusCode != http.StatusOK {
		var spotErr SpotifyError
		err := json.NewDecoder(response.Body).Decode(&spotErr)
		if err != nil {
			return SpotifyUserProfile{}, fmt.Errorf("getting user profile, status code: %d", response.StatusCode)
		}
		if spotErr.Error != "" {
			return SpotifyUserProfile{}, fmt.Errorf("getting user profile, status code: %d, error: %s, description: %s", response.StatusCode, spotErr.Error, spotErr.ErrorDescription)
		}
		return SpotifyUserProfile{}, fmt.Errorf("getting user profile, status code: %d", response.StatusCode)
	}

	slog.InfoContext(ctx, "Successfully retrieved Spotify user profile", "status_code", response.StatusCode)

	// Decode the response body
	var profile SpotifyUserProfile
	err = json.NewDecoder(response.Body).Decode(&profile)
	if err != nil {
		return SpotifyUserProfile{}, fmt.Errorf("decoding response body: %v", err)
	}

	slog.InfoContext(ctx, "Successfully decoded Spotify user profile", "display_name", profile.DisplayName)

	// Return the user profile
	return profile, nil
}
