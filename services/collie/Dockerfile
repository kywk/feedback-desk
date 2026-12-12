FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -o /collie ./cmd/collie

FROM alpine:3.23
COPY --from=build /collie /usr/local/bin/collie
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/collie"]
CMD ["all"]
