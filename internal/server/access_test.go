package server

import "testing"

func TestAccessPolicyUnrestrictedAllowsEverything(t *testing.T) {
	policy := accessPolicy{}
	if !policy.allows("anything/at-all") {
		t.Fatal("expected an unrestricted policy to allow any repository")
	}
	repositories := []string{"a", "b"}
	if got := policy.filter(repositories); len(got) != 2 {
		t.Fatalf("filter() = %#v, want unchanged list", got)
	}
}

func TestAccessPolicyRestrictedMatching(t *testing.T) {
	policy := accessPolicy{restricted: true, patterns: []string{"ops/*", "infra/hooks"}}

	allowed := []string{"ops/repo-one", "infra/hooks"}
	denied := []string{"other/repo", "infra/hooks-extra", "ops/nested/repo"}

	for _, repository := range allowed {
		if !policy.allows(repository) {
			t.Errorf("allows(%q) = false, want true", repository)
		}
	}
	for _, repository := range denied {
		if policy.allows(repository) {
			t.Errorf("allows(%q) = true, want false", repository)
		}
	}
}

func TestAccessPolicyRestrictedWithNoPatternsDeniesAll(t *testing.T) {
	policy := accessPolicy{restricted: true}
	if policy.allows("ops/anything") {
		t.Fatal("expected a restricted policy with no patterns to deny access")
	}
}

func TestAccessPolicyFilter(t *testing.T) {
	policy := accessPolicy{restricted: true, patterns: []string{"ops/*"}}
	repositories := []string{"ops/one", "other/two", "ops/three"}
	got := policy.filter(repositories)
	if len(got) != 2 || got[0] != "ops/one" || got[1] != "ops/three" {
		t.Fatalf("filter() = %#v, want [ops/one ops/three]", got)
	}
}

func TestRepoPatternsFromClaim(t *testing.T) {
	tests := []struct {
		name  string
		value any
		want  []string
	}{
		{name: "nil", value: nil, want: nil},
		{name: "single string", value: "ops/*", want: []string{"ops/*"}},
		{name: "comma separated string", value: "ops/*, infra/hooks ,", want: []string{"ops/*", "infra/hooks"}},
		{name: "json array", value: []any{"ops/*", "infra/hooks"}, want: []string{"ops/*", "infra/hooks"}},
		{name: "json array ignores non-strings", value: []any{"ops/*", 42, "infra/hooks"}, want: []string{"ops/*", "infra/hooks"}},
		{name: "unsupported type", value: 42, want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := repoPatternsFromClaim(tt.value)
			if len(got) != len(tt.want) {
				t.Fatalf("repoPatternsFromClaim(%#v) = %#v, want %#v", tt.value, got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("repoPatternsFromClaim(%#v) = %#v, want %#v", tt.value, got, tt.want)
				}
			}
		})
	}
}

func TestAccessPolicyContextRoundTrip(t *testing.T) {
	ctx := withAccessPolicy(t.Context(), accessPolicy{restricted: true, patterns: []string{"ops/*"}})
	policy := accessPolicyFromContext(ctx)
	if !policy.restricted || len(policy.patterns) != 1 || policy.patterns[0] != "ops/*" {
		t.Fatalf("accessPolicyFromContext() = %#v, want restricted with [ops/*]", policy)
	}
	if got := accessPolicyFromContext(t.Context()); got.restricted {
		t.Fatalf("accessPolicyFromContext() on a bare context = %#v, want unrestricted", got)
	}
}
