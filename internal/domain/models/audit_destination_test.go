package models

import "testing"

func TestAuditTarget(t *testing.T) {
	const arn = "arn:aws:iam::123456789012:role/team/upload+audit"
	for _, bucket := range []string{"corp.events-1", "abc"} {
		if !(AuditTarget{Bucket: bucket, RoleARN: arn}).Valid() {
			t.Fatal(bucket)
		}
	}
	for _, bucket := range []string{"a", "s3://bucket", "--flag", "127.0.0.1", "a..b", "bucket/path", "UPPER"} {
		if (AuditTarget{Bucket: bucket, RoleARN: arn}).Valid() {
			t.Fatal(bucket)
		}
	}
	for _, role := range []string{"", arn + "\n", "arn:aws:iam::123:role/writer", "arn:aws:iam::123456789012:user/writer", "--debug", arn + " bad"} {
		if (AuditTarget{Bucket: "bucket", RoleARN: role}).Valid() {
			t.Fatal(role)
		}
	}
}
