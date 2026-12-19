package audit

import (
	"context"
	"errors"

	"SuperStub/internal/domain/models"
)

// Upload uses temporary credentials for the requested destination only.
type Upload func(context.Context, models.AuditTarget, string, []byte) error

const TestKey = "test-supermock-integration.txt"

var ErrAssumeRole = errors.New("could not assume the audit role")
var ErrUpload = errors.New("could not upload the audit object")

// Do not expose CLI diagnostics, credentials or request bodies to the API.
func UploadMessage(err error) string {
	if errors.Is(err, ErrAssumeRole) {
		return "Could not assume the IAM role. Check the role ARN and trust policy."
	}
	return "Could not write to S3. Check the bucket, region and s3:PutObject permission."
}
