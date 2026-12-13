package models

// An incoming value can satisfy one requirement. Keep duplicates and find a
// distinct assignment even when a broad pattern also matches a narrower one.
func matchDistinctValues(rules []StringMatcher, values []string) bool {
	if len(rules) > len(values) {
		return false
	}
	allLiteral := true
	for _, rule := range rules {
		if rule.EqualTo == nil || rule.CaseInsensitive {
			allLiteral = false
			break
		}
	}
	if allLiteral {
		needed := make(map[string]int, len(rules))
		for _, rule := range rules {
			needed[*rule.EqualTo]++
		}
		for _, value := range values {
			if n := needed[value]; n > 1 {
				needed[value] = n - 1
			} else if n == 1 {
				delete(needed, value)
			}
		}
		return len(needed) == 0
	}
	choices := make([][]int, len(rules))
	for i, rule := range rules {
		for j, value := range values {
			if rule.acceptsValue(value, true, false) {
				choices[i] = append(choices[i], j)
				// At most len(rules)-1 other rules can occupy these values.
				if len(choices[i]) == len(rules) {
					break
				}
			}
		}
		if len(choices[i]) == 0 {
			return false
		}
	}
	owner := make(map[int]int, len(rules))
	visited := make([]int, len(rules))
	var assign func(int, int) bool
	assign = func(rule, attempt int) bool {
		if visited[rule] == attempt {
			return false
		}
		visited[rule] = attempt
		for _, candidate := range choices[rule] {
			if _, used := owner[candidate]; !used {
				owner[candidate] = rule
				return true
			}
		}
		for _, candidate := range choices[rule] {
			if assign(owner[candidate], attempt) {
				owner[candidate] = rule
				return true
			}
		}
		return false
	}
	for i := range rules {
		if !assign(i, i+1) {
			return false
		}
	}
	return true
}
