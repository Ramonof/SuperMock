package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
)

func validateRenderedResponse(ctx context.Context, input *openapi3filter.RequestValidationInput, status int, header http.Header, body []byte) error {
	responses := input.Route.Operation.Responses
	definition := responses.Status(status)
	if definition == nil {
		definition = responses.Default()
	}
	if definition == nil {
		return fmt.Errorf("response status %d is not declared in the contract", status)
	}

	hasBody := input.Request.Method != http.MethodHead && status >= 200 && status != 204 && status != 304
	options := *input.Options
	options.ExcludeResponseBody = !hasBody
	options.IncludeResponseStatus = true
	if hasBody && len(body) > 0 {
		media, _, _ := mime.ParseMediaType(header.Get("Content-Type"))
		if (media == "application/json" || strings.HasSuffix(media, "+json")) && !json.Valid(body) {
			return errors.New("response body is not a complete JSON value")
		}
	}
	// kin-openapi skips HEAD and several redirects entirely. Validate the selected
	// definition as an ordinary response so required headers are checked as well.
	if input.Request.Method == http.MethodHead || status == 301 || status == 304 || status == 307 || status == 308 {
		route := *input.Route
		req := input.Request.Clone(ctx)
		req.Method = http.MethodGet
		route.Operation = &openapi3.Operation{Responses: openapi3.NewResponses(openapi3.WithStatus(200, definition))}
		input = &openapi3filter.RequestValidationInput{Route: &route, Request: req}
		status = 200
	}
	output := &openapi3filter.ResponseValidationInput{RequestValidationInput: input, Header: header, Status: status, Options: &options}
	return openapi3filter.ValidateResponse(ctx, output.SetBodyBytes(body))
}
