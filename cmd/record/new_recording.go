package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
)

type recordingOrder struct {
	existing []int
	added    []int
	first    int64
}

func setRecordingField(raw *json.RawMessage, key string, value any) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(*raw, &fields); err != nil {
		return err
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	fields[key] = data
	*raw, err = json.Marshal(fields)
	return err
}

// Reserve enough priority slots for the entire batch in one pass. Only
// identical request patterns are moved, and only when priority 1 is reached.
func (bundle *recordedBundle) addNew(group []json.RawMessage) (map[int]bool, error) {
	changed := map[int]bool{}
	byPattern := map[string]*recordingOrder{}
	names := map[string]bool{}
	next := map[string]int{}
	for i, raw := range bundle.Mappings {
		var item struct {
			Name     string
			Priority *int32
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, err
		}
		names[item.Name] = true
		key, err := recordedPattern(raw)
		if err != nil {
			return nil, err
		}
		order := byPattern[key]
		if order == nil {
			order = &recordingOrder{first: math.MaxInt32}
			byPattern[key] = order
		}
		priority := int64(5)
		if item.Priority != nil {
			priority = int64(*item.Priority)
		}
		if priority <= 0 {
			return nil, errors.New("invalid mapping priority")
		}
		order.first = min(order.first, priority)
		order.existing = append(order.existing, i)
	}
	for _, raw := range group {
		key, err := recordedPattern(raw)
		if err != nil || key == "" {
			return nil, errors.New("missing recorded request")
		}
		var item struct{ Name string }
		if err = json.Unmarshal(raw, &item); err != nil || item.Name == "" {
			return nil, errors.New("missing recorded name")
		}
		name := item.Name
		for names[name] {
			next[item.Name]++
			name = item.Name + " (recording " + strconv.Itoa(next[item.Name]+1) + ")"
		}
		if name != item.Name {
			if err = setRecordingField(&raw, "name", name); err != nil {
				return nil, err
			}
		}
		names[name] = true
		order := byPattern[key]
		if order == nil {
			order = &recordingOrder{first: 6}
			byPattern[key] = order
		}
		index := len(bundle.Mappings)
		order.added = append(order.added, index)
		bundle.Mappings = append(bundle.Mappings, raw)
		changed[index] = true
	}
	for _, order := range byPattern {
		if len(order.added) == 0 {
			continue
		}
		shift := max(int64(0), int64(len(order.added))+1-order.first)
		if shift > 0 {
			for _, index := range order.existing {
				var item struct{ Priority int64 }
				item.Priority = 5
				if err := json.Unmarshal(bundle.Mappings[index], &item); err != nil {
					return nil, err
				}
				if item.Priority+shift > math.MaxInt32 {
					return nil, fmt.Errorf("mapping %d exceeds maximum priority", index+1)
				}
				if err := setRecordingField(&bundle.Mappings[index], "priority", item.Priority+shift); err != nil {
					return nil, err
				}
				changed[index] = true
			}
		}
		for offset, index := range order.added {
			priority := order.first + shift - int64(offset) - 1
			if err := setRecordingField(&bundle.Mappings[index], "priority", priority); err != nil {
				return nil, err
			}
		}
	}
	return changed, nil
}
