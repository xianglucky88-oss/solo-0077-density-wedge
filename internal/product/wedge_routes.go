package product

import (
	"net/http"

	"local/density-wedge/internal/film"
	"local/density-wedge/internal/webkit"
)

// locateHandler 接收阶梯条定位工单，返回候选仲裁结果；唯一最优时响应内附带已发布逆解。
func locateHandler(w http.ResponseWriter, r *http.Request) {
	var order film.WedgeWorkOrder
	if e := webkit.Decode(r, &order); e != nil {
		webkit.Problem(w, http.StatusBadRequest, e)
		return
	}
	result, e := film.Locate(r.Context(), order)
	if e != nil {
		webkit.Problem(w, http.StatusUnprocessableEntity, e)
		return
	}
	webkit.JSON(w, http.StatusOK, result)
}

// confirmRequest 是人工确认候选的请求体：完整工单 + 候选稳定 ID。
type confirmRequest struct {
	Order       film.WedgeWorkOrder `json:"order"`
	CandidateID string              `json:"candidate_id"`
}

// confirmHandler 在同分歧义被人工确认后发布所选候选的新逆解。
func confirmHandler(w http.ResponseWriter, r *http.Request) {
	var req confirmRequest
	if e := webkit.Decode(r, &req); e != nil {
		webkit.Problem(w, http.StatusBadRequest, e)
		return
	}
	if req.CandidateID == "" {
		webkit.Problem(w, http.StatusBadRequest, errText("缺少 candidate_id"))
		return
	}
	report, e := film.Confirm(r.Context(), req.Order, req.CandidateID)
	if e != nil {
		webkit.Problem(w, http.StatusUnprocessableEntity, e)
		return
	}
	webkit.JSON(w, http.StatusOK, report)
}

type simpleError string

func (e simpleError) Error() string { return string(e) }
func errText(s string) error        { return simpleError(s) }

func mergeChecks(groups ...map[string]webkit.Check) map[string]webkit.Check {
	out := map[string]webkit.Check{}
	for _, g := range groups {
		for k, v := range g {
			out[k] = v
		}
	}
	return out
}
