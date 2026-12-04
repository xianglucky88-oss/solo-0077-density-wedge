package product

import (
	"fmt"
	"net/http"

	"local/density-wedge/internal/leakaudit"
	"local/density-wedge/internal/webkit"
)

const leakEndpoint = "/api/leak-audit"

func leakExtraRoutes() []webkit.ExtraRoute {
	return []webkit.ExtraRoute{
		{Pattern: "GET " + leakEndpoint + "/sample", Handler: leakSample},
		{Pattern: "POST " + leakEndpoint, Handler: leakWork},
	}
}

func leakSample(w http.ResponseWriter, _ *http.Request) {
	webkit.JSON(w, http.StatusOK, leakaudit.BuildSample())
}

func leakWork(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
	var input leakaudit.Input
	if err := webkit.Decode(r, &input); err != nil {
		webkit.Problem(w, http.StatusBadRequest, err)
		return
	}
	report, err := leakaudit.Audit(r.Context(), input)
	if err != nil {
		webkit.Problem(w, http.StatusUnprocessableEntity, err)
		return
	}
	webkit.JSON(w, http.StatusOK, report)
}

func leakAuditCheck(probe webkit.Probe) error {
	var input leakaudit.Input
	if err := probe.Call(http.MethodGet, leakEndpoint+"/sample", nil, &input, http.StatusOK); err != nil {
		return err
	}
	var report leakaudit.Report
	if err := probe.Call(http.MethodPost, leakEndpoint, input, &report, http.StatusOK); err != nil {
		return err
	}
	return leakaudit.AssertCanonical(report)
}

func leakConflictCheck(probe webkit.Probe) error {
	var report leakaudit.Report
	if err := probe.Call(http.MethodPost, leakEndpoint, leakaudit.ConflictSample(), &report, http.StatusOK); err != nil {
		return err
	}
	if report.Status != leakaudit.StatusStopped || report.TrustedPositive || report.CompatibleCount != 0 {
		return fmt.Errorf("冲突分支应停止签发，实际 status=%s trusted=%v compatible=%d",
			report.Status, report.TrustedPositive, report.CompatibleCount)
	}
	return nil
}
