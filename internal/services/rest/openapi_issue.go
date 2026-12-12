package rest

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
)

var errUndeclaredResponse = errors.New("response status is not declared in the contract")

// Journal metadata identifies the rule and field without retaining rejected values.
func contractIssue(direction string, err error) models.ValidationIssue {
	issue := models.ValidationIssue{HTTPMessage: direction, Within: "body", Rule: "format"}
	var request *openapi3filter.RequestError
	var response *openapi3filter.ResponseError
	var size *http.MaxBytesError
	switch {
	case errors.Is(err, routers.ErrMethodNotAllowed):
		issue.Within, issue.Rule = "method", "undeclared"
	case errors.Is(err, routers.ErrPathNotFound):
		issue.Within, issue.Rule = "path", "undeclared"
	case errors.Is(err, errUndeclaredResponse):
		issue.Within, issue.Rule = "status", "undeclared"
	case errors.As(err, &size):
		issue.Rule = "size"
	case errors.As(err, &request):
		if p := request.Parameter; p != nil {
			issue.Within, issue.Field = p.In, p.Name
		}
		if errors.Is(err, openapi3filter.ErrInvalidRequired) {
			issue.Rule = "required"
		}
		if strings.HasPrefix(request.Reason, "header Content-Type has unexpected value") {
			issue.Within, issue.Field = "header", "Content-Type"
		}
	case errors.As(err, &response):
		reason := response.Reason
		if strings.HasPrefix(reason, `response header "`) || strings.HasPrefix(reason, `unable to decode header "`) || strings.HasPrefix(reason, `unable to get header "`) {
			issue.Within = "header"
			if i := strings.IndexByte(reason, '"'); i >= 0 {
				if quoted, e := strconv.QuotedPrefix(reason[i:]); e == nil {
					issue.Field, _ = strconv.Unquote(quoted)
				}
			}
			if strings.HasSuffix(reason, " missing") {
				issue.Rule = "required"
			}
		} else if strings.HasPrefix(reason, "response header Content-Type has unexpected value") {
			issue.Within, issue.Field = "header", "Content-Type"
		}
	}
	var schema *openapi3.SchemaError
	if errors.As(err, &schema) {
		issue.Rule = schema.SchemaField
		if issue.Within == "body" {
			for _, part := range schema.JSONPointer() {
				issue.Field += "/" + strings.NewReplacer("~", "~0", "/", "~1").Replace(part)
				if len(issue.Field) >= 256 {
					break
				}
			}
		}
	}
	issue.Field = strings.ReplaceAll(issue.Field, "\x00", "�")
	if len(issue.Field) > 256 {
		issue.Field = strings.ToValidUTF8(issue.Field[:253], "") + "…"
	}
	return issue
}
