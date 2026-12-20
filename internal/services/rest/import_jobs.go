package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/recording"
	"SuperStub/internal/storage"
	"SuperStub/internal/utils"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

const (
	maxImportJobs    = 256
	maxActiveImports = 4
	importRetention  = time.Hour
)

type importJob struct {
	ID       string            `json:"id"`
	Type     string            `json:"jobType"`
	Status   string            `json:"status"`
	Started  time.Time         `json:"started"`
	Finished *time.Time        `json:"finished,omitempty"`
	Elapsed  string            `json:"elapsed,omitempty"`
	Links    map[string]string `json:"links"`
	Outcome  any               `json:"outcome,omitempty"`
	project  int
	code     int
	done     chan struct{}
}

// Each workspace router owns a separate, bounded result cache. Never retain
// the uploaded files, HTTP requests or credentials in finished job records.
type importJobs struct {
	service *Rest
	mu      sync.Mutex
	jobs    map[string]*importJob
	active  int
}

func (s *Rest) registerImportJobs(api *mux.Router, auth utils.ProjectAuthorizer) {
	j := &importJobs{service: s, jobs: make(map[string]*importJob)}
	api.Handle(wireAPIPath+"/imports", utils.ProjectAccess(auth, http.HandlerFunc(j.submit))).Methods("POST", "OPTIONS")
	api.Handle(wireAPIPath+"/jobs/{job_id}", utils.ProjectReadAccess(auth, http.HandlerFunc(j.get))).Methods("GET", "OPTIONS")
}

func (j *importJobs) begin(project int) *importJob {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.active >= maxActiveImports {
		return nil
	}
	now := time.Now().UTC()
	var oldest *importJob
	for id, v := range j.jobs {
		if v.Finished == nil {
			continue
		}
		if now.Sub(*v.Finished) >= importRetention {
			delete(j.jobs, id)
			continue
		}
		if oldest == nil || v.Finished.Before(*oldest.Finished) {
			oldest = v
		}
	}
	if len(j.jobs) >= maxImportJobs {
		if oldest == nil {
			return nil
		}
		delete(j.jobs, oldest.ID)
	}
	id := uuid.NewString()
	job := &importJob{ID: id, project: project, Type: "multi-import", Status: "RUNNING", Started: now, done: make(chan struct{}),
		Links: map[string]string{"self": fmt.Sprintf("/api/v1/mock-apis/%d/jobs/%s", project, id)}}
	j.jobs[id] = job
	j.active++
	return job
}

func writeJob(w http.ResponseWriter, code int, result any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(result)
}

func (j *importJobs) get(w http.ResponseWriter, r *http.Request) {
	project, _, ok := mappingTarget(w, r)
	if !ok {
		return
	}
	j.mu.Lock()
	job := j.jobs[mux.Vars(r)["job_id"]]
	if job == nil || job.project != project || job.Finished != nil && time.Since(*job.Finished) >= importRetention {
		j.mu.Unlock()
		writeJob(w, 404, importFailure("job not found"))
		return
	}
	snapshot := *job
	j.mu.Unlock()
	writeJob(w, 200, map[string]any{"job": snapshot})
}

func (j *importJobs) submit(w http.ResponseWriter, r *http.Request) {
	project, _, ok := mappingTarget(w, r)
	if !ok {
		return
	}
	if r.URL.RawQuery != "" {
		writeJob(w, 400, importFailure("unexpected import query"))
		return
	}
	input, err := readImportInput(w, r)
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			writeJob(w, 413, importFailure("import exceeds 20 MiB"))
		} else {
			writeJob(w, 400, importFailure(err.Error()))
		}
		return
	}
	job := j.begin(project)
	if job == nil {
		w.Header().Set("Retry-After", "1")
		writeJob(w, 429, importFailure("too many active imports"))
		return
	}
	// PT0S always returns the running representation, even on a fast machine.
	running := *job
	go j.run(context.WithoutCancel(r.Context()), job, input)
	if input.wait > 0 {
		timer := time.NewTimer(input.wait)
		defer timer.Stop()
		select {
		case <-job.done:
			writeJob(w, job.code, job.Outcome)
			return
		case <-r.Context().Done():
			return
		case <-timer.C:
		}
	}
	w.Header().Set("Location", running.Links["self"])
	writeJob(w, 202, map[string]any{"job": running})
}

func (j *importJobs) run(parent context.Context, job *importJob, input importInput) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Minute)
	defer cancel()
	code := http.StatusInternalServerError
	var result any
	defer func() {
		if recover() != nil {
			code = 500
			result = importFailure("import failed")
		}
		now := time.Now().UTC()
		elapsed := strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.9f", now.Sub(job.Started).Seconds()), "0"), ".")
		j.mu.Lock()
		job.Finished = &now
		job.Elapsed = "PT" + elapsed + "S"
		job.Status = "COMPLETE"
		if code >= 400 {
			job.Status = "ERROR"
		}
		job.Outcome, job.code = result, code
		j.active--
		close(job.done)
		j.mu.Unlock()
	}()
	code, result = j.service.executeImport(ctx, job.project, input)
}

func importFailure(detail string) any {
	if len(detail) > 1024 {
		detail = detail[:1024] + "…"
	}
	return map[string]any{"errors": []map[string]string{{"title": "Mock API import failed", "detail": detail}}}
}

func (s *Rest) executeImport(ctx context.Context, project int, input importInput) (int, any) {
	rows, err := input.rows(project)
	if err != nil {
		return 400, importFailure(err.Error())
	}
	if len(rows) == 0 || len(rows) > wireFileLimit {
		return 400, importFailure("expected 1 to 4096 mappings")
	}
	for i, row := range rows {
		if err := s.checkStoredOrigins(project, row); err != nil {
			return 400, importFailure(fmt.Sprintf("mapping %d: %v", i+1, err))
		}
	}
	if input.policy != "" {
		rows, err = s.applyImportPolicy(ctx, project, rows, input.policy)
	} else {
		writer, ok := s.stubSaver.(mappingImporter)
		if !ok {
			return 500, importFailure("mapping import unavailable")
		}
		err = writer.ImportMappings(ctx, project, rows, false, false)
	}
	switch {
	case errors.Is(err, errImportPolicy):
		return 400, importFailure(err.Error())
	case errors.Is(err, storage.ErrAppNotFound):
		return 404, importFailure("project not found")
	case errors.Is(err, storage.ErrConflict):
		return 400, importFailure("conflicting mapping identity, name, route or managed project")
	case errors.Is(err, models.ErrUnknownRateLimit):
		return 400, importFailure("unknown rate limit")
	case err != nil:
		return 500, importFailure("cannot save imported mappings")
	}
	type mappingID struct {
		ID string `json:"id"`
	}
	ids := make([]mappingID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, mappingID{row.MappingUUID})
	}
	return 200, map[string]any{"mappings": ids}
}

var errImportPolicy = errors.New("duplicatePolicy requires static WireMock mappings")

// Match against the locked project using the same rules as HTTP recording.
// Only return inserted or overwritten UUIDs. Priority shifts on neighbouring
// rows are part of the same commit, but are not themselves imported mappings.
func (s *Rest) applyImportPolicy(ctx context.Context, project int, rows []models.RestStub, policy recording.Policy) ([]models.RestStub, error) {
	writer, ok := s.stubSaver.(recordingWriter)
	if !ok {
		return nil, errors.New("recording storage unavailable")
	}
	group := make([]json.RawMessage, len(rows))
	for i, row := range rows {
		item, err := mappingFromStub(row)
		if err != nil {
			return nil, fmt.Errorf("mapping %d: %w", i+1, errImportPolicy)
		}
		group[i], err = normalizeCapture(item, project)
		if err != nil {
			return nil, fmt.Errorf("mapping %d: %w", i+1, errImportPolicy)
		}
	}
	var imported []models.RestStub
	_, err := writer.ApplyRecordedMappings(ctx, project, func(current []models.RestStub) ([]models.RestStub, error) {
		changes, err := planCaptures(current, project, group, policy, uuid.NewString())
		if err != nil {
			return nil, err
		}
		for i := range changes {
			row := &changes[i]
			if row.ID == 0 {
				row.MappingUUID = uuid.NewString()
			} else if policy != recording.Overwrite {
				continue
			}
			imported = append(imported, *row)
		}
		return changes, nil
	})
	return imported, err
}
