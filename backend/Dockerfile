FROM golang:1.27 AS base
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .

FROM base AS test
CMD ["go", "test", "./..."]

FROM base AS build
RUN CGO_ENABLED=0 go build -trimpath -o /out/ ./cmd/server ./cmd/mockprovider

FROM gcr.io/distroless/static-debian12:nonroot AS runtime
COPY --from=build /out/server /out/mockprovider /
ENTRYPOINT ["/server"]
