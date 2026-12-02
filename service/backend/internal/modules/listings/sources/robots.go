package sources

import (
	"strings"
)

// robotsRules are the Allow and Disallow rules of the robots.txt group that applies to us
// (RFC 9309): the group naming our product token, otherwise the * group.
type robotsRules struct {
	rules []robotsRule
}

type robotsRule struct {
	allow   bool
	pattern string
}

// parseRobots reads a robots.txt for the product token (case-insensitive).
func parseRobots(body, token string) *robotsRules {
	token = strings.ToLower(token)
	type group struct {
		agents []string
		rules  []robotsRule
	}
	var groups []*group
	var current *group
	lastWasAgent := false
	for _, line := range strings.Split(body, "\n") {
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		switch key {
		case "user-agent":
			if current == nil || !lastWasAgent {
				current = &group{}
				groups = append(groups, current)
			}
			current.agents = append(current.agents, strings.ToLower(value))
			lastWasAgent = true
		case "allow", "disallow":
			lastWasAgent = false
			if current == nil {
				continue
			}
			if value == "" {
				continue // "Disallow:" with no path allows everything
			}
			current.rules = append(current.rules, robotsRule{allow: key == "allow", pattern: value})
		default:
			lastWasAgent = false
		}
	}
	var mine, star []robotsRule
	foundMine := false
	for _, g := range groups {
		for _, a := range g.agents {
			switch {
			case a == "*":
				star = append(star, g.rules...)
			case a != "" && strings.Contains(token, a):
				mine = append(mine, g.rules...)
				foundMine = true
			}
		}
	}
	if foundMine {
		return &robotsRules{rules: mine}
	}
	return &robotsRules{rules: star}
}

// allowed applies the longest matching rule; on a tie Allow wins; no match allows.
func (r *robotsRules) allowed(path string) bool {
	if path == "/robots.txt" {
		return true
	}
	bestLen, allow := -1, true
	for _, rule := range r.rules {
		if matchRobots(rule.pattern, path) {
			l := len(rule.pattern)
			if l > bestLen || (l == bestLen && rule.allow) {
				bestLen, allow = l, rule.allow
			}
		}
	}
	return allow
}

// matchRobots matches a robots.txt path pattern: '*' is any run of characters, a trailing '$'
// anchors the end; otherwise the pattern is a prefix.
func matchRobots(pattern, path string) bool {
	anchored := strings.HasSuffix(pattern, "$")
	if anchored {
		pattern = strings.TrimSuffix(pattern, "$")
	}
	parts := strings.Split(pattern, "*")
	if !strings.HasPrefix(path, parts[0]) {
		return false
	}
	pos := len(parts[0])
	for i, part := range parts[1:] {
		last := i == len(parts)-2
		if last && anchored {
			return strings.HasSuffix(path[pos:], part)
		}
		j := strings.Index(path[pos:], part)
		if j < 0 {
			return false
		}
		pos += j + len(part)
	}
	if anchored && len(parts) == 1 {
		return path == parts[0]
	}
	return true
}
