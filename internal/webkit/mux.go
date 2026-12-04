package webkit

import (
	"net/http"

	"local/density-wedge/web"
)

type Routes struct {
	Path       string
	BodyLimit  int64
	Sample     func() any
	SampleLong func() any
	Work       http.HandlerFunc
	Checks     map[string]Check
}

func makeHandler(routes Routes) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(web.Assets))
	mux.HandleFunc("GET "+routes.Path+"/sample", func(w http.ResponseWriter, r *http.Request) {
		JSON(w, http.StatusOK, routes.Sample())
	})
	if routes.SampleLong != nil {
		mux.HandleFunc("GET "+routes.Path+"/sample/long", func(w http.ResponseWriter, r *http.Request) {
			JSON(w, http.StatusOK, routes.SampleLong())
		})
	}
	mux.HandleFunc("POST "+routes.Path, func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, routes.BodyLimit)
		routes.Work(w, r)
	})
	return securityHeaders(mux)
}
