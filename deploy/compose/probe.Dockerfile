FROM golang:1.27.5 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/probe ./cmd/probe

FROM golang:1.27.5
WORKDIR /app
COPY --from=build /out/probe /app/probe
CMD ["/app/probe"]
