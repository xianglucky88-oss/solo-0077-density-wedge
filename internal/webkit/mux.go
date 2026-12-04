package webkit

import (
	"net/http"

	"local/density-wedge/web"
)

type Routes struct {
	Path      string
	BodyLimit int64
	Sample    func() any
	Work      http.HandlerFunc
	Checks    map[string]Check
	// Acceptance 提供确定性验收项目 JSON（GET <Path>/acceptance）。
	Acceptance func() any
	// Grading 生成可下载、可独立重开的调色件（POST <Path>/grading）。
	Grading http.HandlerFunc
}

func makeHandler(routes Routes) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(web.Assets))
	mux.HandleFunc("GET "+routes.Path+"/sample", func(w http.ResponseWriter, r *http.Request) {
		JSON(w, http.StatusOK, routes.Sample())
	})
	if routes.Acceptance != nil {
		mux.HandleFunc("GET "+routes.Path+"/acceptance", func(w http.ResponseWriter, r *http.Request) {
			JSON(w, http.StatusOK, routes.Acceptance())
		})
	}
	mux.HandleFunc("POST "+routes.Path, func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, routes.BodyLimit)
		routes.Work(w, r)
	})
	if routes.Grading != nil {
		mux.HandleFunc("POST "+routes.Path+"/grading", func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, routes.BodyLimit)
			routes.Grading(w, r)
		})
	}
	return securityHeaders(mux)
}
