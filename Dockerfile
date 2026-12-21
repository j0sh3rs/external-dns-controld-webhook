FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/external-dns-controld-webhook .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/external-dns-controld-webhook /external-dns-controld-webhook
USER 65532:65532
EXPOSE 8888 8080
ENTRYPOINT ["/external-dns-controld-webhook"]
