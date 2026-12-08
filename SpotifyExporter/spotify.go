package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// spotifyTokenResponse represents the Spotify API response when requesting an access token.
type spotifyTokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
	Scope       string `json:"scope"`
}

// spotifyAPIPaginatedResponse represents a paginated Spotify API response.
type spotifyAPIPaginatedResponse[T any] struct {
	Href     string `json:"href"`
	Items    []T    `json:"items"`
	Limit    int    `json:"limit"`
	Next     string `json:"next"`
	Offset   int    `json:"offset"`
	Previous string `json:"previous"`
	Total    int    `json:"total"`
}

// spotifyError represents a structured error response from the Spotify API.
type spotifyError struct {
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

// spotifyAPIBaseURL is the base URL for Spotify Web API requests.
const spotifyAPIBaseURL = "https://api.spotify.com/v1/"

// spotifyBlobContainerName is the Azure Blob Storage container for Spotify exports.
const spotifyBlobContainerName = "spotify"

// spotifyHTTPTransport returns the custom HTTP transport for Spotify API requests.
//
// The increased MaxIdleConnsPerHost value helps improve performance for concurrent requests.
func spotifyHTTPTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConnsPerHost = 20
	return t
}

var spotifyHTTPClient = &http.Client{
	Timeout:   30 * time.Second,
	Transport: spotifyHTTPTransport(),
}

// getSpotifyAccessToken exchanges the configured refresh token for a short-lived
// Spotify API access token.
//
// It reads SPOTIFY_CLIENT_ID, SPOTIFY_CLIENT_SECRET, and SPOTIFY_REFRESH_TOKEN
// from the environment and returns an error if the HTTP request fails or Spotify
// responds with a non-OK status.
func getSpotifyAccessToken(ctx context.Context) (string, error) {
	// Create the client credentials string.
	applicationCredentialString := os.Getenv("SPOTIFY_CLIENT_ID") + ":" + os.Getenv("SPOTIFY_CLIENT_SECRET")
	applicationCredential := base64.StdEncoding.EncodeToString([]byte(applicationCredentialString))
	slog.DebugContext(ctx, "Getting Spotify access token", "application_credential", applicationCredential[0:3]+"...")

	// Create the request body.
	values := url.Values{}
	values.Set("grant_type", "refresh_token")
	values.Set("refresh_token", os.Getenv("SPOTIFY_REFRESH_TOKEN"))

	// Create the request.
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		"https://accounts.spotify.com/api/token",
		strings.NewReader(values.Encode()),
	)
	if err != nil {
		return "", fmt.Errorf("creating access token request: %w", err)
	}
	// Set the request headers.
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Authorization", "Basic "+applicationCredential)

	// Execute the request.
	response, err := spotifyHTTPClient.Do(request)
	if err != nil {
		return "", fmt.Errorf("executing access token request: %w", err)
	}

	// Ensure the response body is closed after reading.
	defer response.Body.Close()

	// Check for a non-OK status code.
	if response.StatusCode != http.StatusOK {
		var spotErr spotifyError
		err := json.NewDecoder(response.Body).Decode(&spotErr)
		if err != nil {
			return "", fmt.Errorf("decoding Spotify error response, status code: %d: %w", response.StatusCode, err)
		}
		if spotErr.Error != "" {
			return "", fmt.Errorf("getting access token, status code: %d, error: %s, description: %s", response.StatusCode, spotErr.Error, spotErr.ErrorDescription)
		}
		return "", fmt.Errorf("getting access token, status code: %d", response.StatusCode)
	}

	slog.DebugContext(ctx, "Successfully retrieved Spotify access token", "status_code", response.StatusCode)

	// Decode the response body.
	var tokenResponse spotifyTokenResponse
	err = json.NewDecoder(response.Body).Decode(&tokenResponse)
	if err != nil {
		return "", fmt.Errorf("decoding response body: %w", err)
	}

	return tokenResponse.AccessToken, nil
}

// spotifyMaxRateLimitRetries is the number of times a request is retried after a 429 response.
const spotifyMaxRateLimitRetries = 5

// spotifyDefaultRetryDelay is used when a 429 response has no valid Retry-After header.
const spotifyDefaultRetryDelay = time.Second

// doSpotifyRequestWithRetry sends a request to the Spotify API and retries on
// 429 Too Many Requests, waiting for the duration in the Retry-After header.
//
// The caller must close the body of the returned response.
func doSpotifyRequestWithRetry(ctx context.Context, accessToken, method, requestURL string, bodyBytes []byte) (*http.Response, error) {
	for attempt := 0; ; attempt++ {
		// The body reader is consumed by each attempt, so build the request every time.
		request, err := http.NewRequestWithContext(ctx, method, requestURL, bytes.NewReader(bodyBytes))
		if err != nil {
			return nil, fmt.Errorf("creating Spotify API request: %w", err)
		}
		request.Header.Set("Authorization", "Bearer "+accessToken)
		if bodyBytes != nil {
			request.Header.Set("Content-Type", "application/json")
		}

		response, err := spotifyHTTPClient.Do(request)
		if err != nil {
			return nil, fmt.Errorf("executing Spotify API request: %w", err)
		}
		if response.StatusCode != http.StatusTooManyRequests {
			return response, nil
		}

		retryDelay := spotifyDefaultRetryDelay
		if seconds, err := strconv.Atoi(response.Header.Get("Retry-After")); err == nil && seconds >= 0 {
			retryDelay = time.Duration(seconds) * time.Second
		}

		// Drain the body so the connection can be reused, then release it before waiting.
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		if err := response.Body.Close(); err != nil {
			slog.ErrorContext(ctx, "closing Spotify API response body", "error", err)
		}

		if attempt >= spotifyMaxRateLimitRetries {
			return nil, fmt.Errorf("Spotify API rate limit exceeded after %d retries", spotifyMaxRateLimitRetries)
		}

		slog.WarnContext(ctx, "Spotify API rate limited, retrying", "retry_after", retryDelay, "attempt", attempt+1)
		timer := time.NewTimer(retryDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, fmt.Errorf("Spotify API rate limit exceeded and context canceled: %w", ctx.Err())
		case <-timer.C:
		}
	}
}

// invokeSpotifyAPIRequest sends an HTTP request to the Spotify API.
//
// It handles body serialization, query parameters, authentication, and
// pagination. The response is decoded into a [spotifyAPIPaginatedResponse] of
// type T. It returns an error if the request fails or Spotify returns a
// non-success status code.
func invokeSpotifyAPIRequest[T any](ctx context.Context, accessToken string, method string, endpoint string, body any, query url.Values, paginated bool) (*spotifyAPIPaginatedResponse[T], error) {
	// Prepare the request body.
	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshalling request body: %w", err)
		}
	}

	// Resolve relative endpoint URLs against the Spotify API base URL.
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

	// Set the query parameters.
	queryParams := requestURL.Query()
	for key, values := range query {
		// Absolute "next" page URLs already carry the original query parameters.
		if queryParams.Has(key) {
			continue
		}
		for _, value := range values {
			queryParams.Add(key, value)
		}
	}
	queryParams.Set("limit", "50") // Set the page size for paginated requests.
	requestURL.RawQuery = queryParams.Encode()

	slog.InfoContext(ctx, "Invoking Spotify API request", "method", method, "url", requestURL.String())

	// Execute the request, retrying when rate limited.
	response, err := doSpotifyRequestWithRetry(ctx, accessToken, method, requestURL.String(), bodyBytes)
	if err != nil {
		return nil, err
	}
	defer func() {
		err := response.Body.Close()
		if err != nil {
			slog.ErrorContext(ctx, "closing Spotify API response body", "error", err)
		}
	}()

	// Check for a non-success status code.
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var spotErr spotifyError
		err := json.NewDecoder(response.Body).Decode(&spotErr)
		if err != nil {
			return nil, fmt.Errorf("decoding Spotify error response, status code: %d: %w", response.StatusCode, err)
		}
		if spotErr.Error != "" {
			return nil, fmt.Errorf("getting Spotify API response, status code: %d, error: %s, description: %s", response.StatusCode, spotErr.Error, spotErr.ErrorDescription)
		}
		return nil, fmt.Errorf("getting Spotify API response, status code: %d", response.StatusCode)
	}

	slog.DebugContext(ctx, "Successfully executed Spotify API request", "status_code", response.StatusCode)

	// Decode the response body.
	apiResponse := &spotifyAPIPaginatedResponse[T]{}

	if strings.HasSuffix(requestURL.Path, "/me/following") {
		// The "me/following" endpoint wraps the standard response in an "artists" field.
		// Match on the resolved path because paginated requests use an absolute "next" URL.
		var wrappedResponse struct {
			Artists spotifyAPIPaginatedResponse[T] `json:"artists"`
		}
		err = json.NewDecoder(response.Body).Decode(&wrappedResponse)
		if err != nil {
			return nil, fmt.Errorf("decoding Spotify following API response: %w", err)
		}
		apiResponse = &wrappedResponse.Artists
	} else {
		err = json.NewDecoder(response.Body).Decode(apiResponse)
		if err != nil {
			return nil, fmt.Errorf("decoding Spotify API response: %w", err)
		}
	}

	if apiResponse.Items == nil {
		return nil, fmt.Errorf("Spotify API response has no items")
	}

	// Fetch subsequent pages when requested.
	if paginated && apiResponse.Next != "" {
		slog.DebugContext(ctx, "Spotify API response is paginated, fetching next page", "next_page_url", apiResponse.Next)
		nextPageResponse, err := invokeSpotifyAPIRequest[T](ctx, accessToken, method, apiResponse.Next, body, query, paginated)
		if err != nil {
			return nil, err
		}
		apiResponse.Items = append(apiResponse.Items, nextPageResponse.Items...)
	}

	return apiResponse, nil
}

// getSpotifyBlobName generates a timestamped CSV blob name for an export
// container.
func getSpotifyBlobName(exportContainerName string) string {
	return exportContainerName + "/" + time.Now().Format(time.RFC3339) + ".csv"
}
