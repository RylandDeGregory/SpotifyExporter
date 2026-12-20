# SpotifyExporter Performance Improvement Plan

This plan walks through the highest-impact performance improvements for SpotifyExporter, ordered from foundational Go habits up to concurrency and streaming. Each step explains **what to change**, **why it matters**, and **links to official Go and Azure SDK documentation** for the concepts involved.

---

## Why Streaming Alone Isn't Enough

* **Streaming reduces peak memory, not network round-trip time.** Currently, [`invokeSpotifyAPIRequest`](SpotifyExporter/spotify.go#L116) buffers every paginated page into one slice, `generate*CosmosDocuments` duplicates that slice into `[]cosmosDocument` JSON buffers, and `export*ToBlob` builds the full CSV string and copies it to `[]byte`. Because [compute.bicep](infra/modules/compute.bicep) defaults to **512 MB** per Flex Consumption instance, streaming keeps memory flat for large libraries/playlists.
* **Wall-clock latency is dominated by sequential network I/O and repeated client initialization.** Even if you stream page-by-page, uploading Cosmos documents one-by-one or fetching playlists one-by-one still pays a full network round-trip per item. Combining **bounded concurrency** + **client reuse** gives the largest immediate speedup; **page pipelining** (Step 5) then layers streaming on top.

---

## Step 1: Hoist the Regex & Configure a Shared Spotify `http.Client`

**Goal:** Eliminate unnecessary per-row allocations and enable explicit timeouts and HTTP connection pooling for Spotify API calls.

### Checklist
- [x] In [SpotifyExporter/playlist.go](SpotifyExporter/playlist.go), move `regexp.MustCompile("[^a-zA-Z0-9 -]")` out of the loop in [`generatePlaylistItemsCSV`](SpotifyExporter/playlist.go#L170) (line 186) to a package-level `var` (e.g. `var playlistNameSanitizer = regexp.MustCompile(...)`).
- [x] In [SpotifyExporter/spotify.go](SpotifyExporter/spotify.go), define a shared package-level `*http.Client` with:
  - A `Timeout` (e.g. `30 * time.Second`), because `http.DefaultClient` has no timeout.
  - A cloned transport (`http.DefaultTransport.(*http.Transport).Clone()`) with `MaxIdleConnsPerHost` increased (e.g. `20`) so concurrent requests to `api.spotify.com` reuse existing TLS/TCP connections.
- [x] Replace `http.DefaultClient.Do(...)` with the shared client in:
  - [`getSpotifyAccessToken`](SpotifyExporter/spotify.go#L49)
  - [`invokeSpotifyAPIRequest`](SpotifyExporter/spotify.go#L116)
  - [`getSpotifyUserProfile`](SpotifyExporter/user.go#L22)

### Concepts & Docs
* [`regexp` package docs](https://pkg.go.dev/regexp) — A compiled `*regexp.Regexp` is safe for concurrent use by multiple goroutines, so compiling once at package initialization avoids thousands of regex compilations and heap allocations per export.
* [`net/http.Client`](https://pkg.go.dev/net/http#Client) & [`net/http.Transport`](https://pkg.go.dev/net/http#Transport) — `http.Client` and `http.Transport` manage an internal pool of persistent connections and are safe for concurrent reuse across goroutines.

---

## Step 2: Reuse Azure Credentials and SDK Clients (`sync.OnceValues`)

**Goal:** Stop recreating `DefaultAzureCredential`, `azblob.Client`, and `azcosmos.Client` on every export call.

Currently, [`uploadBlobBuffer`](SpotifyExporter/azure.go#L96) calls [`newAzureBlobServiceClient`](SpotifyExporter/azure.go#L36), and every Cosmos export calls [`newCosmosContainerClient`](SpotifyExporter/azure.go#L72). Both call [`newAzureCredential`](SpotifyExporter/azure.go#L25), creating a brand-new `DefaultAzureCredential` each time. Because `DefaultAzureCredential` caches Entra ID tokens *per instance*, [`spotifyUpdateWeekly`](SpotifyExporter/handlers.go#L386) repeats credential discovery, token acquisition, and connection pool setup **6 times** per run.

### Checklist
- [x] In [SpotifyExporter/azure.go](SpotifyExporter/azure.go), wrap credential creation with `sync.OnceValues` (or initialize it once at startup) so one `*azIdentity.DefaultAzureCredential` is shared across the process.
- [x] Initialize and cache the `*azBlob.Client` once when `STORAGE_ENABLED=true` so [`uploadBlobBuffer`](SpotifyExporter/azure.go) reuses the same client and connection pool. Skip Blob initialization when disabled so missing storage configuration does not block startup; explicit Blob export requests return a clear disabled error.
- [x] Initialize and cache the `*azCosmos.Client` once when `COSMOS_ENABLED=true`. Skip Cosmos initialization when disabled so missing Cosmos configuration does not block startup; explicit Cosmos export requests return a clear disabled error. Container clients can still be created once per export without network overhead.

### Concepts & Docs
* [`sync.Once`](https://pkg.go.dev/sync#Once) & [`sync.OnceValues`](https://pkg.go.dev/sync#OnceValues) — Thread-safe lazy initialization (available since Go 1.21; this repo targets Go 1.27 in [SpotifyExporter/go.mod](SpotifyExporter/go.mod)) that guarantees initialization runs once even under concurrent requests.
* [`azidentity.DefaultAzureCredential`](https://pkg.go.dev/github.com/Azure/azure-sdk-for-go/sdk/azidentity#DefaultAzureCredential) — Caches access tokens in memory per instance; Microsoft recommends reusing a single credential instance across clients.
* [`azcosmos.Client`](https://pkg.go.dev/github.com/Azure/azure-sdk-for-go/sdk/data/azcosmos#Client) & [`azblob.Client`](https://pkg.go.dev/github.com/Azure/azure-sdk-for-go/sdk/storage/azblob#Client) — Both clients are safe for concurrent use by multiple goroutines and should be treated as long-lived singletons.

---

## Step 3: Bounded Worker Pool for Cosmos DB Upserts (`errgroup`)

**Goal:** Replace the sequential `for _, document := range documents` upsert loops with a bounded concurrent worker pool.

### Checklist
- [x] Promote `golang.org/x/sync` from an indirect dependency to a direct one by running from `SpotifyExporter/`:
  ```bash
  go get golang.org/x/sync/errgroup
  ```
- [x] In [SpotifyExporter/azure.go](SpotifyExporter/azure.go), add a helper such as `uploadCosmosDocuments(ctx context.Context, containerName string, documents []cosmosDocument, concurrency int) error`:
  1. Fetch/reuse the `*azCosmos.ContainerClient` once before the loop.
  2. Create `g, gCtx := errgroup.WithContext(ctx)` and set a concurrency cap with `g.SetLimit(concurrency)` (start around `10`–`16` and tune against `429` throttling on the 1,000 RU/s Free Tier or Serverless config in [cosmos.bicep](infra/modules/cosmos.bicep); [`cosmosClientOptions`](SpotifyExporter/azure.go#L57) already configures `MaxRetries: 10`).
  3. Loop over `documents` and submit each `containerClient.UpsertItem(gCtx, ...)` call via `g.Go`, returning any upload error from the worker.
  4. Return `g.Wait()`.
- [x] Route Cosmos exports through [`exportToCosmos`](SpotifyExporter/azure.go), which uses the shared bounded [`uploadCosmosDocuments`](SpotifyExporter/azure.go) helper, in:
  - [`getLibraryHandler`](SpotifyExporter/handlers.go#L55)
  - [`getPlaylistHandler`](SpotifyExporter/handlers.go#L217)
  - [`getFollowingHandler`](SpotifyExporter/handlers.go#L136)
  - [`getRecentlyPlayedHandler`](SpotifyExporter/handlers.go#L306)
  - [`spotifyUpdateWeekly`](SpotifyExporter/handlers.go#L387) and [`spotifyUpdateRecentlyPlayedHourly`](SpotifyExporter/handlers.go#L492)

### Concepts & Docs
* [`golang.org/x/sync/errgroup`](https://pkg.go.dev/golang.org/x/sync/errgroup) — Coordinates a group of goroutines working on subtasks, returns the first non-nil error, cancels sibling goroutines via `WithContext`, and provides [`Group.SetLimit`](https://pkg.go.dev/golang.org/x/sync/errgroup#Group.SetLimit) to cap concurrent goroutines (acting as a built-in worker pool).
* [Effective Go: Concurrency](https://go.dev/doc/effective_go#concurrency) — Core introduction to goroutines and why Go multiplexes many lightweight goroutines onto OS threads.
* [`context` package](https://pkg.go.dev/context) — Passing `gCtx` to each upsert in [`uploadCosmosDocuments`](SpotifyExporter/azure.go) ensures in-flight HTTP calls abort promptly if another worker fails or the Function request times out.

---

## Step 4: Parallelize Spotify Playlist Fetches, Handle `429`, and Run Weekly Stages Concurrently

**Goal:** Eliminate sequential playlist-by-playlist fetching in [`getPlaylistHandler`](SpotifyExporter/handlers.go#L216) and [`spotifyUpdateWeekly`](SpotifyExporter/handlers.go#L386), and run independent weekly exports concurrently.

### Checklist
- [x] **Handle Spotify `429 Too Many Requests` in [`invokeSpotifyAPIRequest`](SpotifyExporter/spotify.go#L116):**
  - When `response.StatusCode == http.StatusTooManyRequests`, parse the `Retry-After` header (seconds, falling back to a small default).
  - Wait using `time.NewTimer` inside a `select` with `ctx.Done()` so context cancellation isn't blocked during backoff, then retry up to a bounded number of attempts.
- [x] **Fetch playlist items concurrently:**
  - Extract a helper `fetchAllPlaylistItems(ctx context.Context, accessToken string, playlists []spotifyPlaylist, pagination bool) ([]spotifyPlaylistTrack, error)`.
  - Pre-allocate `results := make([][]spotifyPlaylistTrack, len(playlists))` and use `errgroup.WithContext(ctx)` with `g.SetLimit(spotifyPlaylistFetchConcurrency)`, capped at `15` (tune against observed Spotify throttling).
  - Have each goroutine `i` write *only* to `results[i]` (`results[i] = trackList`) — because each goroutine writes to a disjoint slice index, no `sync.Mutex` is required. After `g.Wait()`, flatten `results` into one `[]spotifyPlaylistTrack`.
  - Use this helper in both [`getPlaylistHandler`](SpotifyExporter/handlers.go#L216) (line 251) and [`spotifyUpdateWeekly`](SpotifyExporter/handlers.go#L386) (line 449).
- [x] **Parallelize independent stages in [`spotifyUpdateWeekly`](SpotifyExporter/handlers.go#L386):**
  - Run the three independent pipelines (`Library`, `Following`, `Playlists`) concurrently in an `errgroup`.
  - Within each pipeline, once items are fetched, run the Blob export and Cosmos export concurrently if both `STORAGE_ENABLED` and `COSMOS_ENABLED` are `true`.

### Concepts & Docs
* [The Go Memory Model](https://go.dev/ref/mem) & [Data Race Detector](https://go.dev/doc/articles/race_detector) — Explains why concurrent writes to disjoint slice indices (`results[i]`) are safe, whereas concurrent `append`s to a shared slice are a data race unless protected by a [`sync.Mutex`](https://pkg.go.dev/sync#Mutex) or sent over a channel.
* [`time.NewTimer`](https://pkg.go.dev/time#NewTimer) & [`select`](https://go.dev/tour/concurrency/5) — Why `select` + `time.NewTimer` is preferred over `time.Sleep` in context-aware goroutines (and remember to call `timer.Stop()` if `ctx.Done()` fires first).

---

## Step 5: Stream & Pipeline Pages (Flat Memory + Overlapped I/O)

**Goal:** Once Steps 1–4 are working, replace "buffer all pages, then write" with a Go producer-consumer pipeline so memory stays bounded regardless of library size and writes start as soon as the first page arrives.

### Checklist
- [ ] **Convert pagination in [`invokeSpotifyAPIRequest`](SpotifyExporter/spotify.go#L116) from recursion to a streaming loop:**
  - Replace the recursive `nextPageResponse` call with an iterative `for nextURL != ""` loop that passes each page's `Items` to a callback (e.g. `onPage func([]T) error`) or sends pages over a channel `chan<- []T` using `select { case ch <- items: case <-ctx.Done(): return ctx.Err() }`.
  - HTTP handlers that need to return a single JSON/CSV HTTP response can supply an `onPage` that appends into a slice; timer/Cosmos exports can dispatch each 50-track page straight into the Step 3 Cosmos worker pool while the next Spotify page downloads.
- [ ] **Stream CSVs to Azure Blob Storage with `io.Pipe` + `UploadStream`:**
  - Instead of building the full CSV in `strings.Builder` and copying to `[]byte`, create `pr, pw := io.Pipe()`.
  - Launch a goroutine (or `errgroup` task) that writes the CSV header and rows through `csv.NewWriter(pw)`, flushes, and finishes with `pw.CloseWithError(err)` (always closing `pw` so `pr` never blocks forever on error).
  - Pass `pr` to `blobClient.UploadStream(ctx, containerName, blobName, pr, nil)`.

### Concepts & Docs
* [Go Blog: Pipelines and cancellation](https://go.dev/blog/pipelines) — The canonical guide to producer/consumer stages, closing channels cleanly, and using `ctx.Done()` to prevent goroutine leaks when a downstream stage fails early.
* [`io.Pipe`](https://pkg.go.dev/io#Pipe) — Connects an `io.Writer` (`csv.Writer`) directly to an `io.Reader` (`UploadStream`) synchronously without buffering the full payload in memory.
* [`azblob.Client.UploadStream`](https://pkg.go.dev/github.com/Azure/azure-sdk-for-go/sdk/storage/azblob#Client.UploadStream) — Streams data from an `io.Reader` to Azure Blob Storage in bounded blocks.

---

## Verification & Benchmarking Along the Way

1. **Always check for concurrency bugs with the Go race detector:**
   ```bash
   cd SpotifyExporter
   go test -race ./...
   go vet ./...
   ```
2. **Measure wall-clock time per step:**
   Add `start := time.Now()` and log `"duration", time.Since(start)` in [`spotifyUpdateWeekly`](SpotifyExporter/handlers.go#L386) and around Cosmos/Spotify helpers so you can compare timings before and after each step (against the local `docker compose` Azurite/Cosmos emulators or Azure).
3. **Micro-benchmark Step 1 (optional practice):**
   Write a `BenchmarkGeneratePlaylistItemsCSV(b *testing.B)` test using [`testing.B`](https://pkg.go.dev/testing#hdr-Benchmarks) and run:
   ```bash
   cd SpotifyExporter
   go test -bench=BenchmarkGeneratePlaylistItemsCSV -benchmem
   ```
   to watch `allocs/op` and `B/op` drop after hoisting `regexp.MustCompile`.
