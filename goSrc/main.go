package main

import (
	"github.com/azure/azure-functions-golang-worker/sdk"
	"github.com/azure/azure-functions-golang-worker/worker"
)

func main() {
	app := sdk.FunctionApp()
	app.HTTP("GreetUser", GreetUserHandler,
		sdk.WithMethods("GET"),
		sdk.WithAuth("anonymous"),
		sdk.WithRoute("hello"),
	)
	app.HTTP("GetLibrary", GetLibraryHandler,
		sdk.WithMethods("GET"),
		sdk.WithAuth("anonymous"),
		sdk.WithRoute("library"),
	)
	app.HTTP("GetFollowing", GetFollowingHandler,
		sdk.WithMethods("GET"),
		sdk.WithAuth("anonymous"),
		sdk.WithRoute("following"),
	)
	app.HTTP("GetPlaylists", GetPlaylistsHandler,
		sdk.WithMethods("GET"),
		sdk.WithAuth("anonymous"),
		sdk.WithRoute("playlists"),
	)
	app.Timer("SpotifyUpdateWeekly", SpotifyUpdateWeekly, sdk.WithSchedule("0 0 0 * * Sun")) // Every Sunday at midnight

	worker.Start(app)
}
