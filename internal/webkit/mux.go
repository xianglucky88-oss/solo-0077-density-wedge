package webkit

import (
	"net/http"

	"local/density-wedge/web"
)

type Routes struct {
	Path        string
	BodyLimit   int64
	Sample      func() any
	OrderSample func() any
	Work        http.HandlerFunc
	Locate      http.HandlerFunc
	Confirm     http.HandlerFunc
	Checks      map[string]Check
}

func makeHandler(routes Routes) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(web.Assets))
	mux.HandleFunc("GET "+routes.Path+"/sample", func(w http.ResponseWriter, r *http.Request) {
		JSON(w, http.StatusOK, routes.Sample())
	})
	if routes.OrderSample != nil {
		mux.HandleFunc("GET "+routes.Path+"/work-order-sample", func(w http.ResponseWriter, r *http.Request) {
			JSON(w, http.StatusOK, routes.OrderSample())
		})
	}
	if routes.Locate != nil {
		mux.HandleFunc("POST "+routes.Path+"/locate", func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, routes.BodyLimit)
			routes.Locate(w, r)
		})
	}
	if routes.Confirm != nil {
		mux.HandleFunc("POST "+routes.Path+"/locate/confirm", func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, routes.BodyLimit)
			routes.Confirm(w, r)
		})
	}
	mux.HandleFunc("POST "+routes.Path, func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, routes.BodyLimit)
		routes.Work(w, r)
	})
	return securityHeaders(mux)
}
