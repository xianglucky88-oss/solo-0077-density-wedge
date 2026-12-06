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
	Extra     []ExtraRoute
}

// ExtraRoute 注册主工作流之外的同进程 API 路由（如双药温对比）。
type ExtraRoute struct {
	Method    string
	Path      string
	BodyLimit int64
	Handler   http.HandlerFunc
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
	for _, extra := range routes.Extra {
		handler := http.Handler(extra.Handler)
		if extra.BodyLimit > 0 {
			limit := extra.BodyLimit
			handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.Body = http.MaxBytesReader(w, r.Body, limit)
				extra.Handler(w, r)
			})
		}
		mux.Handle(extra.Method+" "+extra.Path, handler)
	}
	return securityHeaders(mux)
}
