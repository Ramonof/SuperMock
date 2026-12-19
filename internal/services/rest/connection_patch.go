package rest

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"SuperStub/internal/dbsource"
)

func readConnectionPatch(w http.ResponseWriter, r *http.Request) (dbsource.Patch, bool, error) {
	var patch dbsource.Patch
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	fields, err := connectionPatchFields(dec)
	if err != nil || dec.Decode(new(any)) != io.EOF {
		return patch, false, dbsource.ErrInvalidPatch
	}
	nested, cloud := fields["databaseConnection"]
	targets := map[string]any{"host": &patch.Host, "port": &patch.Port, "username": &patch.Username, "password": &patch.Password}
	if cloud {
		if len(fields) != 1 {
			return patch, false, dbsource.ErrInvalidPatch
		}
		fields, err = connectionPatchFields(json.NewDecoder(bytes.NewReader(nested)))
		if err != nil {
			return patch, false, err
		}
		targets["connectionName"], targets["databaseType"], targets["databaseName"] = &patch.Name, &patch.Driver, &patch.Database
	} else {
		targets["name"], targets["driver"], targets["database"], targets["sslMode"] = &patch.Name, &patch.Driver, &patch.Database, &patch.SSLMode
	}
	for name, raw := range fields {
		target, ok := targets[name]
		if !ok || json.Unmarshal(raw, target) != nil {
			return patch, false, dbsource.ErrInvalidPatch
		}
	}
	if cloud && patch.Driver != nil {
		driver := strings.ToLower(*patch.Driver)
		if driver == "sql_server" {
			driver = "sqlserver"
		}
		patch.Driver = &driver
	}
	return patch, cloud, nil
}

func connectionPatchFields(dec *json.Decoder) (map[string]json.RawMessage, error) {
	opening, err := dec.Token()
	if err != nil || opening != json.Delim('{') {
		return nil, dbsource.ErrInvalidPatch
	}
	fields := make(map[string]json.RawMessage)
	for dec.More() {
		key, err := dec.Token()
		name, ok := key.(string)
		var value json.RawMessage
		if err != nil || !ok || fields[name] != nil || dec.Decode(&value) != nil || string(value) == "null" {
			return nil, dbsource.ErrInvalidPatch
		}
		fields[name] = value
	}
	if end, err := dec.Token(); err != nil || end != json.Delim('}') || len(fields) == 0 {
		return nil, dbsource.ErrInvalidPatch
	}
	return fields, nil
}

func cloudConnection(c dbsource.Connection) map[string]any {
	return map[string]any{"databaseConnection": map[string]any{
		"id": c.ID, "connectionName": c.Name, "databaseType": strings.ToUpper(c.Driver),
		"databaseName": c.Database, "host": c.Host, "port": c.Port, "username": c.Username,
	}}
}
