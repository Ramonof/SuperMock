package models

import (
	"net"
	"regexp"
	"strings"
	"time"
)

type AuditTarget struct {
	Bucket  string `json:"bucket" db:"bucket"`
	RoleARN string `json:"roleArn" db:"role_arn"`
}

var auditBucket = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
var auditRole = regexp.MustCompile(`^arn:aws(-us-gov|-cn)?:iam::[0-9]{12}:role/([a-zA-Z0-9+=,.@_-]+/)*[a-zA-Z0-9+=,.@_-]{1,64}$`)

func (a AuditTarget) Valid() bool {
	return auditBucket.MatchString(a.Bucket) && !strings.Contains(a.Bucket, "..") && net.ParseIP(a.Bucket) == nil &&
		len(a.RoleARN) <= 600 && auditRole.MatchString(a.RoleARN)
}

type AuditDestination struct {
	AuditTarget
	ID              int64      `json:"id,string" db:"id"`
	CreatedAt       time.Time  `json:"createdAt" db:"created_at"`
	LastSuccess     *time.Time `json:"lastSuccess,omitempty" db:"last_success"`
	LastError       *string    `json:"lastError,omitempty" db:"last_error"`
	TestRequestedAt *time.Time `json:"testRequestedAt,omitempty" db:"test_requested_at"`
	TestCompletedAt *time.Time `json:"testCompletedAt,omitempty" db:"test_completed_at"`
	TestError       *string    `json:"testError,omitempty" db:"test_error"`
}
