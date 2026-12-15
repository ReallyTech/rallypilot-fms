package frc2026

import (
	"testing"

	"github.com/penguin04172/rallypilot-fms/internal/season"
)

func TestRulesAreListedOnceEach(t *testing.T) {
	seen := map[string]bool{}
	for _, rule := range (Game{}).Rules() {
		if seen[rule.Number] {
			t.Errorf("%s listed twice", rule.Number)
		}
		seen[rule.Number] = true
		switch rule.Severity {
		case season.RuleMinor, season.RuleMajor, season.RuleEither:
		default:
			t.Errorf("%s severity %q", rule.Number, rule.Severity)
		}
		if rule.Summary == "" {
			t.Errorf("%s has no summary", rule.Number)
		}
	}
	if !seen[ruleG206] {
		t.Error("G206 has an effect but is not listed")
	}
}
