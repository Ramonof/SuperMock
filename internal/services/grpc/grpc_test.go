package grpc

import (
	"bytes"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func multipartProtoRequest(t *testing.T, filename string, content []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("proto", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("POST", "/upload", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	return request
}

func TestCreateFileFromRequestUsesUniqueTempFileAndIgnoresClientPath(t *testing.T) {
	content := []byte("syntax = \"proto3\"; package test;")
	first, err := createFileFromRequest(multipartProtoRequest(t, "../../shared.proto", content))
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(first)
	second, err := createFileFromRequest(multipartProtoRequest(t, "../../shared.proto", content))
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(second)
	if first == second || strings.Contains(first, "shared.proto") || strings.Contains(first, "..") {
		t.Fatalf("temporary paths were not isolated: %q and %q", first, second)
	}
	got, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, content) {
		t.Fatalf("file content=%q, want %q", got, content)
	}
}

func TestCreateFileFromRequestRejectsOversizedMultipartBody(t *testing.T) {
	_, err := createFileFromRequest(multipartProtoRequest(t, "large.proto", bytes.Repeat([]byte("x"), protoUploadMaxBytes+1)))
	if err == nil {
		t.Fatal("expected oversized upload rejection")
	}
	var maxErr *http.MaxBytesError
	if !errors.As(err, &maxErr) && !errors.Is(err, errProtoUploadTooLarge) {
		t.Fatalf("error=%v, want upload size limit error", err)
	}
}
