package audit

import (
	"crypto/sha1"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"SuperStub/internal/domain/models"
)

type Entity struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"entityType"`
}

type Permission struct {
	ID         string `json:"id"`
	FriendlyID string `json:"friendlyId"`
}
type PermissionSet struct {
	Permissions []Permission `json:"permissions"`
}

type ExportEvent struct {
	Subject       *Entity        `json:"subject,omitempty"`
	Permission    *PermissionSet `json:"permission,omitempty"`
	Timestamp     time.Time      `json:"timestamp"`
	EventID       string         `json:"eventId"`
	Entity        Entity         `json:"entity"`
	Parent        Entity         `json:"parentEntity"`
	Organisation  Entity         `json:"organisation"`
	Principal     Entity         `json:"principal"`
	ClientType    string         `json:"clientType"`
	Action        string         `json:"action"`
	ChangedFields []string       `json:"changedFields,omitempty"`
}

func uuidString(id []byte) string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:16])
}

func NewExportEvent(namespace [16]byte, project int, projectName, organisationName string, event models.ProjectAuditEvent) ExportEvent {
	// UUIDv5 makes repeat exports of the same database event deduplicable.
	hash := sha1.New()
	hash.Write(namespace[:])
	hash.Write([]byte(strconv.FormatInt(event.ID, 10)))
	id := hash.Sum(nil)
	id[6] = id[6]&0x0f | 0x50
	id[8] = id[8]&0x3f | 0x80

	projectID := strconv.Itoa(project)
	key := event.ResourceType + "/" + url.PathEscape(event.ResourceName)
	kind := strings.ToUpper(event.ResourceType)
	switch event.ResourceType {
	case "stub":
		kind = "STUB_MAPPING"
		key = event.Protocol + "/" + strconv.Itoa(event.StubID)
	case "setting":
		kind = "MOCK_API_SETTINGS"
	}
	principal := Entity{"unattributed", "Unattributed", "UNKNOWN"}
	if event.Actor != nil {
		principal = Entity{*event.Actor, *event.Actor, "USER"}
	}
	return ExportEvent{
		Timestamp: event.OccurredAt.UTC(), EventID: uuidString(id),
		Entity:       Entity{projectID + "/" + key, event.ResourceName, kind},
		Parent:       Entity{projectID, projectName, "MOCK_API"},
		Organisation: Entity{uuidString(namespace[:]), organisationName, "ORGANISATION"},
		Principal:    principal, ClientType: "UNKNOWN",
		Action: strings.ToUpper(strings.TrimSuffix(event.Action, "d")), ChangedFields: event.ChangedFields,
	}
}
