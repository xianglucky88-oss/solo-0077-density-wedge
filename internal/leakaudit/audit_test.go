package leakaudit

import (
	"context"
	"testing"
)

func TestCanonicalLeakAuditScan(t *testing.T) {
	if err := SelfCheck(); err != nil {
		t.Fatal(err)
	}
}

func TestCanonicalReportCounts(t *testing.T) {
	report, err := Audit(context.Background(), BuildSample())
	if err != nil {
		t.Fatal(err)
	}
	if err := AssertCanonical(report); err != nil {
		t.Fatal(err)
	}
}
