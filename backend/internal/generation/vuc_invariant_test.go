package generation

import (
	"context"
	"errors"
	"testing"
)

func TestLegacyGenerationRefusesConfirmedIndividualVUCDays(t *testing.T) {
	p := testProblem(t)
	p.Groups[0].StudyForm, p.Groups[0].VUCDay = "correspondence", "TH"
	if _, err := Solve(context.Background(), p, Options{}, nil); !errors.Is(err, errLegacyVUC) {
		t.Fatalf("legacy solver failed to refuse an unsupported VUC constraint: %v", err)
	}
}
