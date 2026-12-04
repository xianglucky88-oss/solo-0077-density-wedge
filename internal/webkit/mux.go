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
	// Register 允许产品层在主路由之外挂载额外端点（如多扫描重扫分离）。
	Register func(mux *http.ServeMux)
}

func makeHandler(routes Routes) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(web.Assets))
	mux.HandleFunc("GET "+routes.Path+"/sample", func(w http.ResponseWriter, r *http.Request) {
		JSON(w, http.StatusOK, routes.Sample())
	})
	mux.HandleFunc("POST "+routes.Path, func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, routes.BodyLimit)
		routes.Work(w, r)
	})
	if routes.Register != nil {
		routes.Register(mux)
	}
	return securityHeaders(mux)
}
