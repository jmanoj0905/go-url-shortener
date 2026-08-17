FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /shortener ./cmd/shortener

FROM gcr.io/distroless/static-debian12
COPY --from=build /shortener /shortener
EXPOSE 8080
ENTRYPOINT ["/shortener"]
