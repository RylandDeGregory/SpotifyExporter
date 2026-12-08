package main

import (
	"context"
	"net/http"
	"sync"

	"github.com/azure/azure-functions-golang-worker/sdk"
	"github.com/azure/azure-functions-golang-worker/sdk/bindings"
	"github.com/azure/azure-functions-golang-worker/worker"
)

// withAzureHTTP wraps an HTTP handler function with the Azure service context.
//
// It ensures that the HTTP-triggered function maintains the expected function signature while including the Azure service context.
func withAzureHTTP(az *azureServiceContext, fn func(http.ResponseWriter, *http.Request, *azureServiceContext)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		fn(w, r, az)
	}
}

// withAzureTimer wraps a timer-triggered function with the Azure service context.
//
// It ensures that the timer-triggered function maintains the expected function signature while including the Azure service context.
func withAzureTimer(az *azureServiceContext, fn func(context.Context, bindings.TimerInfo, *azureServiceContext) error) sdk.TimerHandler {
	return func(ctx context.Context, timer bindings.TimerInfo) error {
		return fn(ctx, timer, az)
	}
}

func main() {
	getAzureCredential := sync.OnceValues(newAzureCredential)
	blobClient, err := newAzureBlobServiceClient(getAzureCredential)
	if err != nil {
		panic(err)
	}

	cosmosClient, err := newCosmosClient(getAzureCredential)
	if err != nil {
		panic(err)
	}
	defer cosmosClient.Close()

	azureCtx := &azureServiceContext{
		blobClient:   blobClient,
		cosmosClient: cosmosClient,
	}

	app := sdk.FunctionApp()
	app.HTTP("GreetUser", greetUserHandler,
		sdk.WithMethods("GET"),
		sdk.WithAuth("function"),
		sdk.WithRoute("hello"),
	)
	app.HTTP("GetLibrary", withAzureHTTP(azureCtx, getLibraryHandler),
		sdk.WithMethods("GET"),
		sdk.WithAuth("function"),
		sdk.WithRoute("library"),
	)
	app.HTTP("GetFollowing", withAzureHTTP(azureCtx, getFollowingHandler),
		sdk.WithMethods("GET"),
		sdk.WithAuth("function"),
		sdk.WithRoute("following"),
	)
	app.HTTP("GetPlaylists", withAzureHTTP(azureCtx, getPlaylistHandler),
		sdk.WithMethods("GET"),
		sdk.WithAuth("function"),
		sdk.WithRoute("playlist"),
	)
	app.HTTP("GetRecentlyPlayed", withAzureHTTP(azureCtx, getRecentlyPlayedHandler),
		sdk.WithMethods("GET"),
		sdk.WithAuth("function"),
		sdk.WithRoute("recently-played"),
	)
	app.Timer("SpotifyUpdateWeekly", withAzureTimer(azureCtx, spotifyUpdateWeekly), sdk.WithSchedule("0 0 0 * * Sun"))                           // Every Sunday at midnight.
	app.Timer("SpotifyRecentlyPlayedUpdateHourly", withAzureTimer(azureCtx, spotifyUpdateRecentlyPlayedHourly), sdk.WithSchedule("0 0 * * * *")) // Every hour.

	worker.Start(app)
}
