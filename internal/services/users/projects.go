package users

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"SuperStub/internal/directory"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func (s *Service) projects(w http.ResponseWriter, r *http.Request, user int) {
	page, err := directory.Paginated(r.URL, "sort", "subjectType", "subjectId", "protocol", "role")
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	q := r.URL.Query()
	filter := models.UserProjectFilter{Name: page.Filter, Limit: page.Limit, Offset: page.Offset(), Sort: q.Get("sort")}
	filter.Protocol, filter.Role = q.Get("protocol"), q.Get("role")
	switch filter.Protocol {
	case "", "http", "grpc", "graphql":
	default:
		http.Error(w, "expected protocol http, grpc or graphql", http.StatusBadRequest)
		return
	}
	switch filter.Role {
	case "", "read", "write", "admin":
	default:
		http.Error(w, "expected role read, write or admin", http.StatusBadRequest)
		return
	}
	if q.Has("subjectType") || q.Has("subjectId") {
		filter.SubjectType = q.Get("subjectType")
		id, err := strconv.ParseInt(q.Get("subjectId"), 10, 32)
		if err != nil || id < 1 || filter.SubjectType != "team" && filter.SubjectType != "user" {
			http.Error(w, "provide subjectType user or team together with a positive subjectId", http.StatusBadRequest)
			return
		}
		filter.SubjectID = int(id)
	}
	entries, total, err := s.store.UserProjects(r.Context(), user, filter)
	if errors.Is(err, storage.ErrProjectSort) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, "could not list accessible projects", http.StatusInternalServerError)
		return
	}
	_ = json.NewEncoder(w).Encode(directory.Result(page, "mockApis", entries, total))
}
