package rest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
)

type dynamicStateStorage interface {
	ListDynamicState(context.Context, int, string, int) ([]string, error)
	ReadDynamicState(context.Context, int, string, string) (*string, error)
	WithDynamicState(context.Context, int, func(models.DynamicState) error) error
}

func validateStateOperations(ops []models.StateOperation) (map[string]boundVariable, error) {
	var declared map[string]boundVariable
	if len(ops) > 100 {
		return nil, errors.New("at most 100 state operations per stub")
	}
	for _, op := range ops {
		switch op.Operation {
		case "SET_VARIABLE":
			if op.Context != "" || op.Value == nil || !validRequestVariable(op.Key) {
				return nil, errors.New("SET_VARIABLE requires a literal, non-reserved variable name and a value")
			}
		case "SET":
			if op.Key == "" || op.Value == nil {
				return nil, errors.New("SET requires a key and a value")
			}
		case "DELETE":
			if op.Key == "" || op.Value != nil {
				return nil, errors.New("DELETE requires only a key")
			}
		case "DELETE_CONTEXT":
			if op.Key != "" || op.Value != nil {
				return nil, errors.New("DELETE_CONTEXT accepts only a context")
			}
		default:
			return nil, fmt.Errorf("unknown state operation %q", op.Operation)
		}
		for _, source := range []string{op.Key, op.Context} {
			if _, err := compileTemplate(source, false, declared); err != nil {
				return nil, err
			}
		}
		if op.Value != nil {
			if _, err := compileTemplate(*op.Value, false, declared); err != nil {
				return nil, err
			}
		}
		if op.Operation == "SET_VARIABLE" {
			if declared == nil {
				declared = make(map[string]boundVariable)
			}
			declared[op.Key] = boundVariable{}
		}
	}
	return declared, nil
}

func validRequestVariable(key string) bool {
	switch key {
	case "request", "response", "parameters", "data", "event", "config", "originalRequest", "originalResponse", "previousValue", "this", "else", "true", "false", "null", "undefined":
		return false
	}
	return templateVariableName.MatchString(key)
}

func validStateText(value string) bool {
	return utf8.ValidString(value) && !strings.ContainsRune(value, 0)
}

func (r *templateRenderer) readStateHelper(call *templateHelperCall, scope []loopItem) (any, error) {
	if r.stateLookup == nil {
		return nil, errors.New("state requires an HTTP mock project")
	}
	key, err := r.helperText(call, scope)
	if err != nil {
		return nil, err
	}
	contextName := ""
	if option, ok := call.options["context"]; ok {
		contextName, err = r.textArgument(option, scope)
		if err != nil {
			return nil, err
		}
		if contextName == "" {
			return nil, nil
		}
	} else if r.scopedState != nil {
		contextName = *r.scopedState
		if contextName == "" {
			return nil, nil
		}
	} else if r.defaultStateContext != nil {
		contextName, err = r.defaultStateContext()
		if err != nil {
			return nil, err
		}
	}
	if key == "" || len(key) > 1024 || len(contextName) > 1024 || !validStateText(key) || !validStateText(contextName) {
		return nil, nil
	}
	value, err := r.stateLookup(contextName, key)
	if err != nil || value == nil {
		return nil, err
	}
	return *value, nil
}

func (r *templateRenderer) applyState(tx models.DynamicState, ops []models.StateOperation) error {
	r.plainText = true
	defer func() { r.plainText = false; r.previousValue = nil }()
	for _, op := range ops {
		r.previousValue = nil
		if op.Operation == "SET_VARIABLE" {
			value, err := r.render(*op.Value, 1<<20)
			if err != nil {
				return err
			}
			used := r.requestVariableBytes - r.requestVariables[op.Key].size + len(value)
			if used > maxTemplateOutput {
				return errors.New("request variables exceed size limit")
			}
			if r.requestVariables == nil {
				r.requestVariables = make(map[string]boundVariable)
			}
			r.requestVariables[op.Key] = boundVariable{value: value, size: len(value)}
			r.requestVariableBytes = used
			continue
		}
		var name string
		var err error
		if op.Context == "" && r.defaultStateContext != nil {
			name, err = r.defaultStateContext()
		} else {
			name, err = r.render(op.Context, 1024)
		}
		if err != nil {
			return err
		}
		if !validStateText(name) || op.Context != "" && name == "" {
			return errors.New("empty or invalid explicit state context")
		}
		if op.Operation == "DELETE_CONTEXT" {
			if err = tx.DeleteContext(name); err != nil {
				return err
			}
			continue
		}
		key, err := r.render(op.Key, 1024)
		if err != nil {
			return err
		}
		if key == "" || !validStateText(key) {
			return errors.New("empty or invalid state key")
		}
		switch op.Operation {
		case "SET":
			r.previousValue, err = tx.Get(name, key)
			if err != nil {
				return err
			}
			value, err := r.render(*op.Value, 1<<20)
			if err != nil {
				return err
			}
			if !validStateText(value) {
				return errors.New("invalid state text")
			}
			if err = tx.Set(name, key, value); err != nil {
				return err
			}
		case "DELETE":
			if err = tx.Delete(name, key); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Rest) prepareStubResponse(w http.ResponseWriter, req *http.Request, project int, stub *models.RestStub, path, escapedPath string, rows models.CSVTable, batch *webhookBatch, proxy *proxyResponse, guard *stateGuard) error {
	if stub.Type == "mountebank" && stub.Fault == "" {
		if err := s.renderMBCopy(stub, req, path, project); err != nil {
			return err
		}
	}
	ops := stub.StateOperations()
	hooks := stub.Webhooks()
	if req.Header.Get(webhookHop) == "1" {
		hooks = nil
	}
	var file PlaybackFileTemplate
	if stub.Type == fileTemplateType {
		stored, err := decodeStoredFile(stub.ResponseBody)
		if err != nil {
			return err
		}
		file = stored.PlaybackFileTemplate
		stub.ResponseBody, stub.Type = stored.Name, "template"
	} else if store, ok := s.stubProvider.(*playbackStore); ok {
		file = store.fileTemplates[stub.ID-1]
	}
	renderResponse := (stub.Type == "template" || proxy != nil && proxy.Templated) && stub.Fault == ""
	if !renderResponse && len(ops) == 0 && len(hooks) == 0 {
		return nil
	}
	r := templateRenderer{request: newRequestMetadata(req, path).withStubPath(*stub, escapedPath), rows: rows,
		readBody: func() ([]byte, error) {
			if proxy == nil && len(ops) == 0 && len(hooks) == 0 {
				return io.ReadAll(http.MaxBytesReader(w, req.Body, 1<<20))
			}
			if req.ContentLength > 1<<20 {
				return nil, &http.MaxBytesError{Limit: 1 << 20}
			}
			return peekRequestBody(req, 1<<20)
		}}
	r.bindMockKeys(req.Context(), project, s.stubProvider)
	r.bindSigner(req.Context(), project, s.stubProvider)
	readDefault := s.defaultContextSource(req.Context(), project)
	r.setDefaultContext(readDefault)
	render := func() error {
		if renderResponse {
			if proxy != nil {
				if err := proxy.render(stub, &r); err != nil {
					return err
				}
			} else if file.Files != nil {
				if err := file.render(stub, &r); err != nil {
					return err
				}
			} else if err := renderTemplateResponse(stub, &r); err != nil {
				return err
			}
		}
		// Snapshot callback values while this request's state transaction is still open.
		s.webhooks.prepareBatch(batch, hooks, &r, project, stub.ID)
		return nil
	}
	store, ok := s.stubProvider.(dynamicStateStorage)
	if !slices.ContainsFunc(ops, func(op models.StateOperation) bool { return op.Operation != "SET_VARIABLE" }) {
		if ok {
			r.stateList = func(name string, limit int) ([]string, error) {
				return store.ListDynamicState(req.Context(), project, name, limit)
			}
			r.stateLookup = func(name, key string) (*string, error) {
				return store.ReadDynamicState(req.Context(), project, name, key)
			}
		}
		if len(ops) > 0 {
			if err := r.applyState(nil, ops); err != nil {
				return err
			}
		}
		if err := render(); err != nil {
			return err
		}
		return nil
	}
	if !ok {
		return errors.New("dynamic state unavailable")
	}
	// Resolve any request body before taking the writer lock. Non-templated
	// responses may also consume it after the operations run.
	defaultTemplate, err := readDefault()
	if err != nil {
		return err
	}
	usesBody := func(source string) bool {
		return strings.Contains(source, "request.body") || strings.Contains(source, "originalRequest.body") ||
			(strings.Contains(source, "request.parts") || strings.Contains(source, "originalRequest.parts")) && r.multipartBoundary() != ""
	}
	needsBody := usesBody(defaultTemplate) || renderResponse && (file.Files != nil && !file.Literal || usesBody(stub.ResponseBody) || usesBody(stub.ResponseHeaders))
	for _, op := range ops {
		needsBody = needsBody || usesBody(op.Context) || usesBody(op.Key) || op.Value != nil && usesBody(*op.Value)
	}
	for _, hook := range hooks {
		needsBody = needsBody || usesBody(hook.Method) || usesBody(hook.URL) || usesBody(hook.Body)
		for _, header := range hook.Headers {
			needsBody = needsBody || usesBody(header)
		}
	}
	if needsBody {
		// Prefetch outside the SQL lock. Only an expression that actually uses
		// the body should observe a size limit or a transport error.
		readBody := sync.OnceValues(r.readBody)
		_, _ = readBody()
		r.readBody = readBody
	}
	err = store.WithDynamicState(req.Context(), project, func(tx models.DynamicState) error {
		if err := guard.check(tx, stub.StateMatchers()); err != nil {
			return err
		}
		r.bindMockKeys(req.Context(), project, tx)
		r.bindSigner(req.Context(), project, tx)
		r.stateList = tx.List
		r.stateLookup = tx.Get
		if err := r.applyState(tx, ops); err != nil {
			return err
		}
		return render()
	})
	return err
}

var errEmptyStateContext = errors.New("default state context resolved to an empty or invalid value")

func (s *Rest) defaultContextSource(ctx context.Context, project int) func() (string, error) {
	return sync.OnceValues(func() (string, error) {
		if settings, ok := s.stubProvider.(stateSettingsStore); ok {
			return settings.DefaultStateContext(ctx, project)
		}
		return "", nil
	})
}
func (r *templateRenderer) setDefaultContext(readDefault func() (string, error)) {
	r.defaultStateContext = sync.OnceValues(func() (string, error) {
		source, err := readDefault()
		if err != nil || source == "" {
			return "", err
		}
		selector := templateRenderer{request: r.request, plainText: true, readBody: func() ([]byte, error) {
			if err := r.loadBody(); err != nil {
				return nil, err
			}
			return []byte(r.body), nil
		}}
		name, err := selector.render(source, 1024)
		if err == nil && (name == "" || !validStateText(name)) {
			return "", errEmptyStateContext
		}
		return name, err
	})
}

func (r *templateRenderer) listStateHelper(call *templateHelperCall, scope []loopItem, limit int) (any, error) {
	if r.stateList == nil {
		return nil, errors.New("listState requires an HTTP mock project")
	}
	name, err := r.helperText(call, scope)
	if err != nil {
		return nil, err
	}
	if (name == "" && call.args[0].constant != "") || !validStateText(name) || len(name) > 1024 {
		return []any{}, nil
	}
	values, err := r.stateList(name, limit)
	if err != nil {
		return nil, err
	}
	result := make([]any, len(values))
	for i, v := range values {
		result[i] = v
	}
	return result, nil
}

func (r *templateRenderer) writeStateContext(out *strings.Builder, call *templateHelperCall, scope []loopItem, limit int) error {
	name, err := r.helperText(call, scope)
	if err != nil {
		return err
	}
	if !validStateText(name) || len(name) > 1024 {
		return errors.New("invalid state context")
	}
	outer := r.scopedState
	r.scopedState = &name
	defer func() { r.scopedState = outer }()
	return r.write(out, call.body, scope, limit)
}
