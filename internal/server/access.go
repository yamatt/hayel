package server

import (
	"context"
	"path"
	"strings"
)

// accessPolicy describes which repository paths the current request may use.
// restricted is false when no repo-access claim is configured, meaning every
// repository is allowed, matching Hayel's default single-user behaviour.
type accessPolicy struct {
	restricted bool
	patterns   []string
}

func (p accessPolicy) allows(repository string) bool {
	if !p.restricted {
		return true
	}
	return matchesAnyRepoPattern(repository, p.patterns)
}

func (p accessPolicy) filter(repositories []string) []string {
	if !p.restricted {
		return repositories
	}
	filtered := make([]string, 0, len(repositories))
	for _, repository := range repositories {
		if matchesAnyRepoPattern(repository, p.patterns) {
			filtered = append(filtered, repository)
		}
	}
	return filtered
}

func matchesAnyRepoPattern(repository string, patterns []string) bool {
	for _, pattern := range patterns {
		if repository == pattern {
			return true
		}
		if matched, err := path.Match(pattern, repository); err == nil && matched {
			return true
		}
	}
	return false
}

// repoPatternsFromClaim normalizes an OIDC claim value into repo path patterns.
// IdPs differ in how they shape a claim built from one or more group values, so
// this accepts a single string, a comma-separated string, or a JSON array of
// strings, and ignores anything else.
func repoPatternsFromClaim(value any) []string {
	switch v := value.(type) {
	case string:
		return splitRepoPatterns(v)
	case []any:
		patterns := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					patterns = append(patterns, trimmed)
				}
			}
		}
		return patterns
	default:
		return nil
	}
}

func splitRepoPatterns(value string) []string {
	parts := strings.Split(value, ",")
	patterns := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			patterns = append(patterns, trimmed)
		}
	}
	return patterns
}

type contextKey int

const accessPolicyContextKey contextKey = 0

func withAccessPolicy(ctx context.Context, policy accessPolicy) context.Context {
	return context.WithValue(ctx, accessPolicyContextKey, policy)
}

func accessPolicyFromContext(ctx context.Context) accessPolicy {
	policy, _ := ctx.Value(accessPolicyContextKey).(accessPolicy)
	return policy
}
