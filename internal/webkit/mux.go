package webkit

import (
	"net/http"

	"local/density-wedge/web"
)

type ExtraRoute struct {
	Pattern string
	Handler http.HandlerFunc
}

type Routes struct {
	Path      string
	BodyLimit int64
	Sample    func() any
	Work      http.HandlerFunc
	Checks    map[string]Check
	Extra     []ExtraRoute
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
	for _, route := range routes.Extra {
		mux.HandleFunc(route.Pattern, route.Handler)
	}
	return securityHeaders(mux)
}
