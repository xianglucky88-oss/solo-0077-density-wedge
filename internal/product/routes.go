package product

import (
	"local/density-wedge/internal/film"
	"local/density-wedge/internal/webkit"
	"net/http"
)

const endpoint = "/api/density-wedge"

func Routes() webkit.Routes {
	checks := checks()
	for name, check := range tempChecks() {
		checks[name] = check
	}
	return webkit.Routes{
		Path: endpoint, BodyLimit: 10 << 20, Sample: func() any { return sample() },
		Work: work, Checks: checks, Extra: tempExtraRoutes(),
	}
}
func work(w http.ResponseWriter, r *http.Request) {
	var in film.Input
	if e := webkit.Decode(r, &in); e != nil {
		webkit.Problem(w, 400, e)
		return
	}
	out, e := film.Process(r.Context(), in)
	if e != nil {
		webkit.Problem(w, 422, e)
		return
	}
	webkit.JSON(w, 200, out)
}
