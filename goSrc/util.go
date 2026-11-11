package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
)

type SpotifyTokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
	Scope       string `json:"scope"`
}

type SpotifyApiPaginatedResponse[T any] struct {
	Href     string `json:"href"`
	Items    []T    `json:"items"`
	Limit    int    `json:"limit"`
	Next     string `json:"next"`
	Offset   int    `json:"offset"`
	Previous string `json:"previous"`
	Total    int    `json:"total"`
}

type SpotifyError struct {
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

const spotifyAPIBaseURL = "https://api.spotify.com/v1/"

func GetSpotifyAccessToken(ctx context.Context) (string, error) {
	// Create client credentials string
	applicationCredentialString := os.Getenv("SPOTIFY_CLIENT_ID") + ":" + os.Getenv("SPOTIFY_CLIENT_SECRET")
	applicationCredential := base64.StdEncoding.EncodeToString([]byte(applicationCredentialString))
	slog.DebugContext(ctx, "Getting Spotify access token", "application_credential", applicationCredential[0:5]+"...")

	// Create request body
	values := url.Values{}
	values.Set("grant_type", "refresh_token")
	values.Set("refresh_token", os.Getenv("SPOTIFY_REFRESH_TOKEN"))

	// Create request
	request, err := http.NewRequest(
		http.MethodPost,
		"https://accounts.spotify.com/api/token",
		strings.NewReader(values.Encode()),
	)
	if err != nil {
		return "", fmt.Errorf("creating access token request: %v", err)
	}
	// Set request headers
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Authorization", "Basic "+applicationCredential)

	// Execute request
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", fmt.Errorf("executing access token request: %v", err)
	}

	// Ensure the response body is closed after reading
	defer response.Body.Close()

	// Check for non-200 status code
	if response.StatusCode != http.StatusOK {
		var spotErr SpotifyError
		err := json.NewDecoder(response.Body).Decode(&spotErr)
		if err != nil {
			return "", fmt.Errorf("decoding Spotify error response, status code: %d", response.StatusCode)
		}
		if spotErr.Error != "" {
			return "", fmt.Errorf("getting access token, status code: %d, error: %s, description: %s", response.StatusCode, spotErr.Error, spotErr.ErrorDescription)
		}
		return "", fmt.Errorf("getting access token, status code: %d", response.StatusCode)
	}

	slog.DebugContext(ctx, "Successfully retrieved Spotify access token", "status_code", response.StatusCode)

	// Decode the response body
	var tokenResponse SpotifyTokenResponse
	err = json.NewDecoder(response.Body).Decode(&tokenResponse)
	if err != nil {
		return "", fmt.Errorf("decoding response body: %v", err)
	}

	// Return the access token
	return tokenResponse.AccessToken, nil
}

func InvokeSpotifyApiRequest[T any](ctx context.Context, accessToken string, method string, endpoint string, body any, query url.Values, paginated bool) (*SpotifyApiPaginatedResponse[T], error) {
	// Prepare request body
	var requestBodyReader *strings.Reader
	if body != nil {
		bodyBytes, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshalling request body: %v", err)
		}
		requestBodyReader = strings.NewReader(string(bodyBytes))
	} else {
		requestBodyReader = strings.NewReader("")
	}

	// Parse the endpoint URL and resolve it against the base URL if it's relative
	requestURL, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("parse Spotify endpoint: %w", err)
	}
	if !requestURL.IsAbs() {
		baseURL, err := url.Parse(spotifyAPIBaseURL)
		if err != nil {
			return nil, fmt.Errorf("parse Spotify API base URL: %w", err)
		}
		requestURL = baseURL.ResolveReference(requestURL)
	}

	// Set query params
	queryParams := requestURL.Query()
	for key, values := range query {
		for _, value := range values {
			queryParams.Add(key, value)
		}
	}
	queryParams.Set("limit", "50") // Set the limit to 50 for paginated requests
	requestURL.RawQuery = queryParams.Encode()

	slog.InfoContext(ctx, "Invoking Spotify API request", "method", method, "url", requestURL.String())

	// Create request
	request, err := http.NewRequestWithContext(
		ctx,
		method,
		requestURL.String(),
		requestBodyReader,
	)
	if err != nil {
		return nil, fmt.Errorf("creating Spotify API request: %v", err)
	}

	// Set request headers
	request.Header.Set("Authorization", "Bearer "+accessToken)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}

	// Execute request
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("executing Spotify API request: %w", err)
	}

	// Check for non-success status code
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var spotErr SpotifyError
		err := json.NewDecoder(response.Body).Decode(&spotErr)
		if err != nil {
			return nil, fmt.Errorf("decoding Spotify error response, status code: %d", response.StatusCode)
		}
		if spotErr.Error != "" {
			return nil, fmt.Errorf("getting Spotify API response, status code: %d, error: %s, description: %s", response.StatusCode, spotErr.Error, spotErr.ErrorDescription)
		}
		return nil, fmt.Errorf("getting Spotify API response, status code: %d", response.StatusCode)
	}

	slog.DebugContext(ctx, "Successfully executed Spotify API request", "status_code", response.StatusCode)

	// Decode the response body
	apiResponse := &SpotifyApiPaginatedResponse[T]{}

	if endpoint == "me/following" {
		var wrappedResponse struct {
			Artists SpotifyApiPaginatedResponse[T] `json:"artists"`
		}
		err = json.NewDecoder(response.Body).Decode(&wrappedResponse)
		if err != nil {
			return nil, fmt.Errorf("decoding Spotify following API response: %v", err)
		}
		apiResponse = &wrappedResponse.Artists
	} else {
		err = json.NewDecoder(response.Body).Decode(apiResponse)
		if err != nil {
			return nil, fmt.Errorf("decoding Spotify API response: %v", err)
		}
	}

	if apiResponse.Items == nil {
		return nil, fmt.Errorf("Spotify API response has no items")
	}

	// Handle pagination if required
	if paginated && apiResponse.Next != "" {
		slog.DebugContext(ctx, "Spotify API response is paginated, fetching next page", "next_page_url", apiResponse.Next)
		nextPageResponse, err := InvokeSpotifyApiRequest[T](ctx, accessToken, method, apiResponse.Next, body, query, paginated)
		if err != nil {
			return nil, err
		}
		apiResponse.Items = append(apiResponse.Items, nextPageResponse.Items...)
	}

	return apiResponse, nil
}
