package analyzers

import "testing"

func TestIsSecretFinding(t *testing.T) {
	cases := []struct {
		name    string
		finding Finding
		want    bool
	}{
		{"built-in secrets", Finding{AnalyzerID: "secrets"}, true},
		{"gitleaks", Finding{AnalyzerID: "gitleaks-secrets"}, true},
		{"trivy secret", Finding{AnalyzerID: "container-trivy", Metadata: map[string]any{"kind": "secret"}}, true},
		{"trivy vulnerability", Finding{AnalyzerID: "container-trivy", Metadata: map[string]any{"kind": "vulnerability"}}, false},
		{"trivy untagged", Finding{AnalyzerID: "container-trivy"}, false},
		{"other analyzer", Finding{AnalyzerID: "semgrep", Metadata: map[string]any{"kind": "secret"}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsSecretFinding(tc.finding); got != tc.want {
				t.Fatalf("IsSecretFinding() = %v, want %v", got, tc.want)
			}
		})
	}
}
