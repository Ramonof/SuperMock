package rest

import (
	"encoding/json"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
)

func importRouteKey(s models.RestStub) string {
	var conditions []byte
	if s.URLCondition() != nil || s.RequestConditions.Count() > 0 || s.ScenarioRule() != nil || s.CSVBinding() != nil {
		route := *s.RequestConditions
		route.Metadata = nil
		route.RecordedBodyFile = false
		route.MountebankCORS = false
		conditions, _ = json.Marshal(route)
	}
	return strings.Join([]string{s.Path, s.Method, s.QueryParams, strconv.FormatInt(int64(s.EffectivePriority()), 10), string(conditions)}, "\x00")
}
