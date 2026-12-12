package rest

import (
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
)

func importRouteKey(s models.RestStub) string {
	return strings.Join([]string{s.Path, s.Method, s.QueryParams, strconv.FormatInt(int64(s.EffectivePriority()), 10)}, "\x00")
}
