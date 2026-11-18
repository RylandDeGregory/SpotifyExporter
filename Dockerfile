# Azure Functions Flex Consumption Go worker-only container.
# The Functions host runs outside the image.
# See: https://aka.ms/flex-container-blog
FROM golang:1.27-trixie AS build

WORKDIR /src

COPY SpotifyExporter/go.mod SpotifyExporter/go.sum ./
RUN go mod download

COPY SpotifyExporter/*.go ./
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -mod=readonly -trimpath -ldflags="-s -w" -o /out/app .

FROM gcr.io/distroless/static-debian13:nonroot

WORKDIR /home/site/wwwroot
COPY --from=build --chmod=0555 /out/app ./app
COPY SpotifyExporter/host.json ./host.json

USER 65532:65532
ENTRYPOINT ["/home/site/wwwroot/app"]
