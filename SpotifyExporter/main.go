package main

import (
	"github.com/azure/azure-functions-golang-worker/sdk"
	"github.com/azure/azure-functions-golang-worker/worker"
)

func main() {
	app := sdk.FunctionApp()
	app.HTTP("GreetUser", greetUserHandler,
		sdk.WithMethods("GET"),
		sdk.WithAuth("function"),
		sdk.WithRoute("hello"),
	)
	app.HTTP("GetLibrary", getLibraryHandler,
		sdk.WithMethods("GET"),
		sdk.WithAuth("function"),
		sdk.WithRoute("library"),
	)
	app.HTTP("GetFollowing", getFollowingHandler,
		sdk.WithMethods("GET"),
		sdk.WithAuth("function"),
		sdk.WithRoute("following"),
	)
	app.HTTP("GetPlaylists", getPlaylistHandler,
		sdk.WithMethods("GET"),
		sdk.WithAuth("function"),
		sdk.WithRoute("playlist"),
	)
	app.HTTP("GetRecentlyPlayed", getRecentlyPlayedHandler,
		sdk.WithMethods("GET"),
		sdk.WithAuth("function"),
		sdk.WithRoute("recently-played"),
	)
	app.Timer("SpotifyUpdateWeekly", spotifyUpdateWeekly, sdk.WithSchedule("0 0 0 * * Sun"))                           // Every Sunday at midnight.
	app.Timer("SpotifyRecentlyPlayedUpdateHourly", spotifyUpdateRecentlyPlayedHourly, sdk.WithSchedule("0 0 * * * *")) // Every hour.

	worker.Start(app)
}
