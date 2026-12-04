package product

import (
	"errors"
	"net/http"
	"sync"

	"local/density-wedge/internal/realign"
	"local/density-wedge/internal/webkit"
)

// realignEndpoint 是多扫描重扫列偏差分离工作流的 HTTP 入口。
const realignEndpoint = "/api/realign"

// realignStore 保存上一份成功校正；冲突或无效工单不会覆盖它。
type realignStore struct {
	mu   sync.Mutex
	last *realign.Result
}

func (s *realignStore) solve(wo realign.WorkOrder) (*realign.Result, error) {
	res, err := realign.Solve(wo)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.last = res
	s.mu.Unlock()
	return res, nil
}

func (s *realignStore) lastResult() *realign.Result {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

func registerRealign(store *realignStore) func(*http.ServeMux) {
	return func(mux *http.ServeMux) {
		mux.HandleFunc("GET "+realignEndpoint+"/sample", func(w http.ResponseWriter, r *http.Request) {
			webkit.JSON(w, http.StatusOK, realign.SampleWorkOrder())
		})
		mux.HandleFunc("GET "+realignEndpoint+"/last", func(w http.ResponseWriter, r *http.Request) {
			last := store.lastResult()
			if last == nil {
				webkit.Problem(w, http.StatusNotFound, errors.New("尚无成功校正可保留"))
				return
			}
			webkit.JSON(w, http.StatusOK, last)
		})
		mux.HandleFunc("POST "+realignEndpoint, func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
			var wo realign.WorkOrder
			if e := webkit.Decode(r, &wo); e != nil {
				webkit.Problem(w, http.StatusBadRequest, e)
				return
			}
			res, err := store.solve(wo)
			if err != nil {
				var ce *realign.ConflictError
				if errors.As(err, &ce) {
					webkit.JSON(w, http.StatusUnprocessableEntity, map[string]any{
						"error":              ce.Error(),
						"conflict":           ce,
						"retained_last_good": store.lastResult() != nil,
					})
					return
				}
				var ie *realign.InvalidError
				if errors.As(err, &ie) {
					webkit.Problem(w, http.StatusBadRequest, ie)
					return
				}
				webkit.Problem(w, http.StatusUnprocessableEntity, err)
				return
			}
			res.Markdown = realign.RenderMarkdown(wo, realign.Truth{}, res)
			webkit.JSON(w, http.StatusOK, res)
		})
	}
}

func mergeChecks(groups ...map[string]webkit.Check) map[string]webkit.Check {
	out := map[string]webkit.Check{}
	for _, g := range groups {
		for k, v := range g {
			out[k] = v
		}
	}
	return out
}
