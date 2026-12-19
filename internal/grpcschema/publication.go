package grpcschema

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"SuperStub/internal/domain/models"
)

var ErrVersionChanged = errors.New("gRPC descriptor or stubs changed during push")

// GET /grpc/stub need not return rows in ID order. Bind the version to
// both exported files and the same ID order used for matching at runtime.
func ProjectTag(descriptor []byte, stubs []models.GrpcStub) (string, error) {
	rows := append([]models.GrpcStub{}, stubs...)
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	// Driver-specific timestamp formatting has no effect on matching.
	var zero models.GrpcStub
	for i := range rows {
		rows[i].CreatedAt = zero.CreatedAt
	}
	h := sha256.New()
	digest := sha256.Sum256(descriptor)
	h.Write(digest[:])
	if err := json.NewEncoder(h).Encode(rows); err != nil {
		return "", err
	}
	return fmt.Sprintf(`"%x"`, h.Sum(nil)), nil
}

// Use the same validation for CLI preflight and server-side publication.
func ValidatePublication(bundle *models.WireGRPC, validateTemplate func(string) error) error {
	if bundle == nil || bundle.Stubs == nil {
		return errors.New("expected gRPC descriptor and stubs array")
	}
	schema, err := Parse(bundle.Descriptor)
	if err != nil {
		return err
	}
	names := map[string]bool{}
	for i, stub := range bundle.Stubs {
		if strings.TrimSpace(stub.Name) == "" || strings.ContainsRune(stub.Name, 0) || names[stub.Name] {
			return fmt.Errorf("gRPC stub %d requires a distinct nonempty name", i+1)
		}
		names[stub.Name] = true
		if err := schema.ValidateStub(stub); err != nil {
			return fmt.Errorf("gRPC stub %d: %w", i+1, err)
		}
		if stub.ResponseTemplate && strings.Contains(stub.ResponseBody, "{{") {
			if err := validateTemplate(stub.ResponseBody); err != nil {
				return fmt.Errorf("gRPC stub %d: %w", i+1, err)
			}
		}
	}
	return nil
}
