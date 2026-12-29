FROM golang:1.27.5 AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY operator/go.mod operator/go.sum ./operator/
RUN cd operator && go mod download
COPY . .
# Operator 是独立 module，必须在 operator 目录里编译，不能从根 module 找这个包。
WORKDIR /src/operator
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/manager ./cmd/manager

FROM gcr.io/distroless/static:nonroot
COPY --from=build /out/manager /manager
USER 65532:65532
ENTRYPOINT ["/manager"]
