package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Reconstruct the tail from committed mappings on each flush. A failed write
// must never advance the scenario or leave a transition to a missing step.
func (bundle *recordedBundle) addScenarios(group []json.RawMessage, session string) (map[int]bool, error) {
	start := len(bundle.Mappings)
	changed, err := bundle.addNew(group)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	terminal := map[string]int{}
	for i, raw := range bundle.Mappings[:start] {
		var old struct{ ScenarioName, NewScenarioState string }
		if err = json.Unmarshal(raw, &old); err != nil {
			return nil, err
		}
		if !strings.Contains(old.ScenarioName, "-"+session+"-") {
			continue
		}
		counts[old.ScenarioName]++
		if old.NewScenarioState == "" {
			if _, ok := terminal[old.ScenarioName]; ok {
				return nil, errors.New("ambiguous recording scenario")
			}
			terminal[old.ScenarioName] = i
		}
	}
	for i := start; i < len(bundle.Mappings); i++ {
		raw := &bundle.Mappings[i]
		key, err := recordedPattern(*raw)
		if err != nil {
			return nil, err
		}
		var entry struct {
			Request struct{ Method, URL, URLPath string }
		}
		if err = json.Unmarshal(*raw, &entry); err != nil {
			return nil, err
		}
		path, _, _ := strings.Cut(entry.Request.URL, "?")
		if path == "" {
			path = entry.Request.URLPath
		}
		// Limit the human-readable portion; the digest covers the entire pattern.
		runes := []rune(path)
		path = string(runes[:min(len(runes), 100)])
		digest := sha256.Sum256([]byte(key))
		name := fmt.Sprintf("scenario-%s-%s-%s-%x", entry.Request.Method, path, session, digest[:12])
		required := "Started"
		if counts[name] > 0 {
			previous, ok := terminal[name]
			if !ok {
				return nil, errors.New("recording scenario has no terminal state")
			}
			required = fmt.Sprintf("step-%d-%s", counts[name]+1, name)
			if err = setRecordingField(&bundle.Mappings[previous], "newScenarioState", required); err != nil {
				return nil, err
			}
			changed[previous] = true
		}
		if err = setRecordingField(raw, "scenarioName", name); err != nil {
			return nil, err
		}
		if err = setRecordingField(raw, "requiredScenarioState", required); err != nil {
			return nil, err
		}
		counts[name]++
		terminal[name] = i
	}
	return changed, nil
}
