package rest

import "github.com/getkin/kin-openapi/openapi3"

// Version 66 stored the example identity but not its path/method/status/media
// group. Recover that relationship from the last saved document before replacement.
func previousOpenAPIGroups(document string) (map[string]string, error) {
	doc, err := openapi3.NewLoader().LoadFromData([]byte(document))
	if err != nil {
		return nil, err
	}
	groups := map[string]string{}
	if doc.Paths == nil {
		return groups, nil
	}
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			if op.Responses == nil || op.Extensions["x-supermock-variants"] != nil {
				continue
			}
			for status, ref := range op.Responses.Map() {
				if status == "422" || status == "400" {
					continue
				}
				if len(ref.Value.Content) == 0 {
					key := *openAPISourceKey(path, method, status, "application/json", "")
					groups[key] = key
				}
				for media, entry := range ref.Value.Content {
					group := *openAPISourceKey(path, method, status, media, "")
					if len(entry.Examples) == 0 {
						groups[group] = group
					}
					for example := range entry.Examples {
						groups[*openAPISourceKey(path, method, status, media, example)] = group
					}
				}
			}
		}
	}
	return groups, nil
}
