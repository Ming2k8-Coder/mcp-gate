package routing

import "testing"

func TestShadowEvaluatorComparesWithoutSideEffects(t *testing.T) {
	eval := NewShadowEvaluator(
		func(in string) string { return "gemini-web" },
		func(in string) string {
			if in == "chore" {
				return "local-llm"
			}
			return "gemini-web"
		},
	)

	d1, c1 := eval.Evaluate("tr-1", "code")
	if d1 != "gemini-web" || !c1.Agreed {
		t.Fatalf("expected primary=gemini-web agreed=true, got d=%q comp=%+v", d1, c1)
	}
	d2, c2 := eval.Evaluate("tr-2", "chore")
	if d2 != "gemini-web" || c2.Agreed || c2.Candidate != "local-llm" {
		t.Fatalf("shadow must not override primary decision, got d=%q comp=%+v", d2, c2)
	}

	rep := eval.Report()
	if rep.Total != 2 || rep.Agreed != 1 || rep.Diverged != 1 || rep.AgreementRate != 0.5 {
		t.Fatalf("unexpected shadow report: %+v", rep)
	}
}
