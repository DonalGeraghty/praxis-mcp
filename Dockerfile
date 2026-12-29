FROM golang:1.26.5-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /praxis .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /praxis /praxis
ENV PORT=8080
EXPOSE 8080
ENTRYPOINT ["/praxis"]
