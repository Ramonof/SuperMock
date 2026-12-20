FROM golang:1.26-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -o app .

FROM alpine:latest
RUN apk add --no-cache git openssh-client
WORKDIR /root/
COPY --from=builder /app/app .
COPY --from=builder /app/internal/services/rest/fakerdata/LICENSE /app/internal/services/rest/fakerdata/README.md /usr/share/licenses/datafaker/
COPY --from=builder /app/internal/services/rest/javafaker/LICENSE /app/internal/services/rest/javafaker/README.md /usr/share/licenses/javafaker/
COPY --from=builder /app/internal/services/rest/blns/LICENSE /usr/share/licenses/blns/
RUN test -s /usr/share/licenses/datafaker/LICENSE \
    && test -s /usr/share/licenses/javafaker/LICENSE \
    && test -s /usr/share/licenses/blns/LICENSE
CMD ["./app"]