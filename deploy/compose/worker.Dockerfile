FROM golang:1.27.5 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/worker ./cmd/worker

FROM golang:1.27.5
WORKDIR /app
COPY --from=build /out/worker /app/worker
COPY migrations /app/migrations
CMD ["/app/worker"]
